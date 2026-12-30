package whatsapp

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"strings"

	"aphel/contracts/messaging"
)

type object = map[string]any

const (
	documentKind = "document"
	unnamed      = "arquivo"
	usualLocale  = "pt_BR"
	usualButton  = "Ver opções"
)

var withoutBreaks = strings.NewReplacer(`"`, "", "\r", "", "\n", "")

func form(media *messaging.Media) (contentType string, body []byte, err error) {
	var output bytes.Buffer
	writer := multipart.NewWriter(&output)
	filename := cmp.Or(withoutBreaks.Replace(media.Filename), unnamed)
	header := textproto.MIMEHeader{
		"Content-Disposition": {fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename)}, "Content-Type": {media.MimeType},
	}
	part, err := writer.CreatePart(header)
	if err == nil {
		_, err = part.Write(media.Bytes)
	}
	return writer.FormDataContentType(), output.Bytes(), errors.Join(err,
		writer.WriteField("messaging_product", messaging.WhatsApp), writer.WriteField("type", media.MimeType), writer.Close())
}

func (g *graph) upload(ctx context.Context, media *messaging.Media) (string, error) {
	if media == nil {
		return "", messaging.Refused(codeMediaInvalid, "o arquivo da mensagem não veio")
	}
	if len(media.Bytes) > largestMedia {
		return "", messaging.Refused(codeMediaLarge, "o arquivo passa de 16 MB")
	}
	if _, _, err := mime.ParseMediaType(media.MimeType); err != nil || !strings.Contains(media.MimeType, "/") {
		return "", messaging.Refused(codeMediaInvalid, "tipo de arquivo inválido")
	}
	contentType, body, err := form(media)
	if err != nil {
		return "", err
	}
	answered, err := g.ask(ctx, http.MethodPost, g.address("media"), contentType, body)
	if err != nil {
		return "", err
	}
	id, told := textAt(answered, "id")
	if !told {
		return "", messaging.Failed(codeProvider, "the provider returned no media id")
	}
	return id, nil
}

func (g *graph) attach(ctx context.Context, media *messaging.Media) (object, error) {
	if media != nil && media.URL != nil {
		return object{"link": *media.URL}, nil
	}
	id, err := g.upload(ctx, media)
	return object{"id": id}, err
}

func filenameOf(media *messaging.Media, fallback *string) string {
	if media != nil && strings.TrimSpace(media.Filename) != "" {
		return media.Filename
	}
	if fallback != nil {
		return *fallback
	}
	return unnamed
}

func kindOr(written string, known ...string) string {
	if slices.Contains(known, written) {
		return written
	}
	return documentKind
}

func textOr(written *string) string {
	if written == nil {
		return ""
	}
	return *written
}

func (g *graph) compose(ctx context.Context, message *messaging.Outgoing) (object, error) {
	switch message.Content.Type {
	case messaging.MediaContent:
		return g.media(ctx, message)
	case messaging.ButtonsContent:
		return interactive("button", message.Body, buttonsOf(message.Content.Options)), nil
	case messaging.ListContent:
		return interactive("list", message.Body, sectionsOf(&message.Content)), nil
	case messaging.TemplateContent:
		return g.template(ctx, message)
	}
	return object{"type": "text", "text": object{"preview_url": false, "body": message.Body}}, nil
}

func (g *graph) media(ctx context.Context, message *messaging.Outgoing) (object, error) {
	kind := kindOr(message.Content.Kind, "image", "audio", "video", "sticker")
	sent, err := g.attach(ctx, message.Media)
	if err != nil {
		return nil, err
	}
	if kind != "audio" && kind != "sticker" && strings.TrimSpace(message.Body) != "" && !strings.HasPrefix(message.Body, "[") {
		sent["caption"] = message.Body
	}
	if kind == documentKind {
		sent["filename"] = filenameOf(message.Media, message.Content.Filename)
	}
	return object{"type": kind, kind: sent}, nil
}

func interactive(kind, body string, action object) object {
	return object{"type": "interactive", "interactive": object{"type": kind, "body": object{"text": body}, "action": action}}
}

func buttonsOf(options []messaging.ChoiceOption) object {
	buttons := make([]object, len(options))
	for index, option := range options {
		buttons[index] = object{"type": "reply", "reply": object{"id": option.ID, "title": option.Title}}
	}
	return object{"buttons": buttons}
}

func sectionsOf(content *messaging.Content) object {
	sections := make([]object, len(content.Sections))
	for index, section := range content.Sections {
		rows := make([]object, len(section.Options))
		for position, option := range section.Options {
			rows[position] = object{"id": option.ID, "title": option.Title, "description": textOr(option.Description)}
		}
		sections[index] = object{"title": textOr(section.Title), "rows": rows}
	}
	button := content.Button
	if strings.TrimSpace(button) == "" {
		button = usualButton
	}
	return object{"button": button, "sections": sections}
}

func (g *graph) template(ctx context.Context, message *messaging.Outgoing) (object, error) {
	content := &message.Content
	if strings.TrimSpace(content.Name) == "" {
		return nil, messaging.Refused(codeProvider, "informe o modelo")
	}
	language := content.Language
	if strings.TrimSpace(language) == "" {
		language = usualLocale
	}
	var components []object
	if message.Media != nil {
		header, err := g.header(ctx, message)
		if err != nil {
			return nil, err
		}
		components = append(components, object{"type": "header", "parameters": []object{header}})
	}
	if len(content.Parameters) > 0 {
		values := make([]object, len(content.Parameters))
		for index, value := range content.Parameters {
			values[index] = object{"type": "text", "text": value}
		}
		components = append(components, object{"type": "body", "parameters": values})
	}
	template := object{"name": content.Name, "language": object{"code": language}}
	if len(components) > 0 {
		template["components"] = components
	}
	return object{"type": "template", "template": template}, nil
}

func (g *graph) header(ctx context.Context, message *messaging.Outgoing) (object, error) {
	kind, fallback := documentKind, (*string)(nil)
	if header := message.Content.Header; header != nil {
		kind, fallback = kindOr(header.Kind, "image", "video"), header.Filename
	}
	sent, err := g.attach(ctx, message.Media)
	if err == nil && kind == documentKind {
		sent["filename"] = filenameOf(message.Media, fallback)
	}
	return object{"type": kind, kind: sent}, err
}
