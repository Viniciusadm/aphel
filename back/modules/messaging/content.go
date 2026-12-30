package messaging

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/files"
)

const longestListOption = 24

func (o *outgoing) checkFile(ctx context.Context, field, written string) error {
	if id, valid := clock.ParseID(written); valid {
		file, err := files.Find(ctx, id)
		if err != nil || file != nil {
			return err
		}
	}
	return invalidReply(field, "arquivo não encontrado")
}

func checkOptions(options []messaging.ChoiceOption, longest int) error {
	seen := map[string]bool{}
	for _, option := range options {
		id, title := strings.TrimSpace(option.ID), strings.TrimSpace(option.Title)
		if id == "" || seen[id] {
			return invalidReply("content.options", "cada opção precisa de um id único")
		}
		seen[id] = true
		if title == "" || utf8.RuneCountInString(title) > longest {
			return invalidReply("content.options", fmt.Sprintf("o texto de cada opção pode ter até %d caracteres", longest))
		}
	}
	return nil
}

func (o *outgoing) checkMedia(ctx context.Context, rules *messaging.Limits) error {
	if !rules.Media || !slices.Contains([]string{"image", "audio", "video", "document"}, o.content.Kind) {
		return invalidReply("content.kind", "tipo de mídia não aceito pelo canal")
	}
	return o.checkFile(ctx, "content.file_id", o.content.FileID)
}

func (o *outgoing) checkButtons(rules *messaging.Limits) error {
	if len(o.content.Options) == 0 || len(o.content.Options) > rules.MaxButtons {
		return invalidReply("content.options", fmt.Sprintf("use de 1 a %d botões", rules.MaxButtons))
	}
	return checkOptions(o.content.Options, rules.MaxButtonTitle)
}

func (o *outgoing) checkList(rules *messaging.Limits) error {
	if strings.TrimSpace(o.content.Button) == "" || utf8.RuneCountInString(o.content.Button) > rules.MaxButtonTitle {
		return invalidReply("content.button", "informe o texto do botão da lista")
	}
	var options []messaging.ChoiceOption
	for _, section := range o.content.Sections {
		options = append(options, section.Options...)
	}
	if len(options) == 0 || len(options) > rules.MaxListOptions {
		return invalidReply("content.sections", fmt.Sprintf("use de 1 a %d opções", rules.MaxListOptions))
	}
	return checkOptions(options, longestListOption)
}

func (o *outgoing) checkTemplate(ctx context.Context, rules *messaging.Limits) error {
	if !rules.Templates {
		return invalidReply("content", "este canal não usa modelos")
	}
	if strings.TrimSpace(o.content.Name) == "" || strings.TrimSpace(o.content.Language) == "" {
		return invalidReply("content.name", "informe o modelo e o idioma")
	}
	header := o.content.Header
	if header == nil {
		return nil
	}
	if !rules.Media || !slices.Contains([]string{"image", "video", "document"}, header.Kind) {
		return invalidReply("content.header.kind", "tipo de cabeçalho não aceito pelo canal")
	}
	return o.checkFile(ctx, "content.header.file_id", header.FileID)
}

func (o *outgoing) check(ctx context.Context, rules *messaging.Limits) error {
	if o.body == "" && o.content.Type != messaging.MediaContent && o.content.Type != messaging.TemplateContent {
		return invalidReply("body", "escreva a mensagem")
	}
	if o.content.Type == messaging.TextContent {
		return nil
	}
	if rules == nil {
		return invalidReply("content", "este canal só envia texto")
	}
	switch o.content.Type {
	case messaging.MediaContent:
		return o.checkMedia(ctx, rules)
	case messaging.ButtonsContent:
		return o.checkButtons(rules)
	case messaging.ListContent:
		return o.checkList(rules)
	}
	return o.checkTemplate(ctx, rules)
}

func previewOf(content *messaging.Content) string {
	switch content.Type {
	case messaging.MediaContent:
		return strings.TrimSpace("[" + content.Kind + "] " + textOr(content.Filename))
	case messaging.TemplateContent:
		return "[modelo] " + content.Name
	}
	return ""
}
