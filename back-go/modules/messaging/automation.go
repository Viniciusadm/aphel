package messaging

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/messaging"
	"aphel/fault"
	"aphel/record"
	"aphel/text"
)

const (
	longestText      = 4096
	longestParameter = 1024
	noReader         = "the record does not say who receives the message"
	templateTogether = "informe o nome e o idioma do modelo juntos"
)

var messageTriggers = []*automation.Trigger{
	automation.OnRecordEvent(messaging.EventReceived, "Mensagem recebida", "A message arrived (WhatsApp, e-mail or another channel) in a conversation linked to the record", automation.Automatable),
	automation.OnRecordEvent(messaging.EventSent, "Mensagem enviada", "Someone replied in a conversation linked to the record", automation.Automatable),
	automation.OnRecordEvent(eventLinked, "Conversa vinculada", "A conversation was linked to the record, by hand or when a message opened the record", automation.Automatable),
}

func textShape(most int) map[string]any { return map[string]any{"type": "string", "maxLength": most} }

func templateShape(more map[string]any) map[string]any {
	shape := map[string]any{
		"body": textShape(longestText), "template_name": textShape(longestTemplate), "template_language": textShape(longestLanguage),
		"template_parameters": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 10}, "attachment": textShape(longestTemplate),
	}
	for key, value := range more {
		shape[key] = value
	}
	return shape
}

func requiresReply(*record.Entity, map[string]any) []access.Permission {
	return []access.Permission{canReply}
}

func unreadable(config map[string]any, key string) bool {
	id := automation.Text(config, key)
	_, valid := clock.ParseID(id)
	return id != "" && !strings.Contains(id, "{{") && !valid
}

func checkMessage(validation *automation.Validation, config map[string]any) {
	validation.RequiredText(config, "body", longestText)
	if (automation.Text(config, "template_name") == "") != (automation.Text(config, "template_language") == "") {
		validation.Problem("template_language", templateTogether)
	}
}

func parametersOf(config map[string]any) []string {
	written, _ := config["template_parameters"].([]any)
	parameters := []string{}
	for _, item := range written {
		if value, ok := item.(string); ok {
			parameters = append(parameters, text.Cut(value, longestParameter))
		}
	}
	return parameters
}

func templateOf(config map[string]any, withFile bool) *messaging.Content {
	name, language := automation.Text(config, "template_name"), automation.Text(config, "template_language")
	if name == "" || language == "" {
		return nil
	}
	content := &messaging.Content{Type: messaging.TemplateContent, Name: name, Language: language, Parameters: parametersOf(config)}
	if id := automation.Text(config, "attachment"); withFile && id != "" {
		content.Header = &messaging.TemplateHeader{Kind: "document", FileID: id}
	}
	return content
}

func contentOf(config map[string]any) messaging.Content {
	if id := automation.Text(config, "attachment"); id != "" {
		return messaging.Content{Type: messaging.MediaContent, Kind: "document", FileID: id}
	}
	return messaging.Content{Type: messaging.TextContent}
}

type sentByAutomation struct {
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id"`
	Template       bool   `json:"template"`
}

func (m *message) automated() sentByAutomation {
	return sentByAutomation{m.conversationID, m.id, m.kind == string(messaging.TemplateContent)}
}

func bodyOf(config map[string]any) (string, error) {
	body := automation.Text(config, "body")
	if body == "" {
		return "", fault.New(fault.Validation, "", "the message is empty")
	}
	return body, nil
}

var sendMessage = &automation.Action{
	Key: "messaging.send_message", Label: "Enviar mensagem",
	Description: "Sends a message in the most recent conversation linked to the record (WhatsApp, e-mail...). Outside the WhatsApp 24-hour window the approved template is sent instead, when one is set. " +
		"`attachment` (a file id, or a template such as {{trigger.payload.signed_file_id}}) sends the file as a document with the text as its caption; outside the window only the template goes",
	Config:   map[string]any{"type": "object", "properties": templateShape(nil), "required": []string{"body"}, "additionalProperties": false},
	Supports: automation.Automatable, Permissions: requiresReply,
	Check: func(_ context.Context, validation *automation.Validation, config map[string]any) error {
		before := len(validation.Problems)
		validation.OnlyKeys(config, "body", "template_name", "template_language", "template_parameters", "attachment")
		if len(validation.Problems) > before {
			return nil
		}
		checkMessage(validation, config)
		if unreadable(config, "attachment") {
			validation.Problem("attachment", "informe o id de um arquivo ou um modelo")
		}
		return nil
	},
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		body, err := bodyOf(config)
		if err != nil {
			return nil, err
		}
		id, err := latestLinked(ctx, step.Record)
		if err != nil {
			return nil, err
		}
		if id == "" {
			return nil, fault.New(fault.Validation, codeNoConversation, "the record has no conversation to send the message to")
		}
		found, err := storedConversation(ctx, id)
		if err != nil {
			return nil, err
		}
		own, err := findChannel(ctx, found.channelID)
		if err != nil {
			return nil, err
		}
		if own == nil {
			return nil, noChannel()
		}
		content := contentOf(config)
		if template := templateOf(config, false); template != nil && (own.enabled == nil || !own.windowOpen(found)) {
			body, content = "", *template
		}
		written, err := own.compose(ctx, found, body, content)
		if err != nil {
			return nil, err
		}
		queued, err := found.queue(ctx, own, written)
		if err != nil {
			return nil, err
		}
		return queued.automated(), nil
	},
}

func recipientShape(more map[string]any) map[string]any {
	shape := map[string]any{
		"type":  map[string]any{"type": "string", "enum": []string{"phone", "user", "field", "record"}},
		"phone": textShape(64), "user_id": textShape(64), "field": textShape(200),
	}
	for key, value := range more {
		shape[key] = value
	}
	return map[string]any{"type": "object", "properties": shape, "required": []string{"type"}}
}

var sendToPhone = &automation.Action{
	Key: "messaging.send_to_phone", Label: "Enviar mensagem para um telefone",
	Description: "Sends a message to a phone (WhatsApp...), opening the conversation when there is none. `to` is {type: phone, phone}, {type: user, user_id}, {type: record} (the record's own phone) " +
		"or {type: field, field}, where field is a user, phone or record field, optionally of a referenced record (organization_id.owner_id). `to.fallback` (same shape) receives instead when the first " +
		"recipient is empty or has no phone. A user receives on the notification phone. Opt-outs are respected. On channels with a reply window (Meta) a number that has not written in the last 24 hours " +
		"only gets the approved template",
	Config: map[string]any{
		"type": "object", "required": []string{"to", "body"}, "additionalProperties": false,
		"properties": templateShape(map[string]any{
			"to":         recipientShape(map[string]any{"fallback": recipientShape(nil)}),
			"channel_id": map[string]any{"type": "string", "format": "uuid", "readOnly": true},
			"purpose":    map[string]any{"type": "string", "enum": []string{string(transactional), string(marketing)}},
		}),
	},
	Supports: automation.Automatable, Permissions: requiresReply, Check: checkSendToPhone,
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		body, err := bodyOf(config)
		if err != nil {
			return nil, err
		}
		to, _ := config["to"].(map[string]any)
		sent, err := deliverTo(ctx, step, config, body, to)
		if fallback, declared := to["fallback"].(map[string]any); declared && fault.Is(err, codeWithoutPhone) {
			sent, err = deliverTo(ctx, step, config, body, fallback)
		}
		if err != nil {
			return nil, err
		}
		return sent.automated(), nil
	},
}

func deliverTo(ctx context.Context, step *automation.Step, config map[string]any, body string, to map[string]any) (*message, error) {
	reader, err := readerOf(ctx, step, to)
	if err != nil {
		return nil, err
	}
	written := &outreach{to: reader, body: body, content: contentOf(config), template: templateOf(config, true), purpose: transactional, about: &step.Record}
	written.channelID, _ = clock.ParseID(automation.Text(config, "channel_id"))
	if chosen, known := parsePurpose(automation.Text(config, "purpose")); known {
		written.purpose = chosen
	}
	return written.send(ctx)
}

func readerOf(ctx context.Context, step *automation.Step, to map[string]any) (reader recipient, err error) {
	switch kind := automation.Text(to, "type"); kind {
	case "record":
		return recipient{record: &step.Record}, nil
	case "phone":
		reader.phone = automation.Text(to, "phone")
	case "user":
		reader.userID = automation.Text(to, "user_id")
	case "field":
		return readerInField(ctx, step, automation.Text(to, "field"))
	default:
		return reader, fault.New(fault.Validation, "", "the recipient must be phone, user, field or record")
	}
	if reader.phone == "" && reader.userID == "" {
		return reader, withoutPhone(noReader)
	}
	return reader, nil
}

func checkSendToPhone(ctx context.Context, validation *automation.Validation, config map[string]any) error {
	before := len(validation.Problems)
	validation.OnlyKeys(config, "to", "channel_id", "body", "template_name", "template_language", "template_parameters", "attachment", "purpose")
	if len(validation.Problems) > before {
		return nil
	}
	if to, declared := config["to"].(map[string]any); !declared {
		validation.Problem("to", "is required")
	} else if err := checkReader(ctx, validation, to, true); err != nil {
		return err
	}
	checkMessage(validation, config)
	for _, key := range []string{"channel_id", "attachment"} {
		if unreadable(config, key) {
			validation.Problem(key, "informe um id ou um modelo")
		}
	}
	if written := automation.Text(config, "purpose"); written != "" && !slices.Contains([]purpose{transactional, marketing}, purpose(written)) {
		validation.Problem("purpose", "must be transactional or marketing")
	}
	return nil
}

func checkReader(ctx context.Context, validation *automation.Validation, to map[string]any, first bool) error {
	switch automation.Text(to, "type") {
	case "record":
	case "phone":
		if phone := automation.Text(to, "phone"); !strings.HasPrefix(phone, "+") && !strings.Contains(phone, "{{") {
			validation.Problem("to.phone", "use the international format, such as +55 61 99999-0000")
		}
	case "user":
		if id := automation.Text(to, "user_id"); id == "" {
			validation.Problem("to.user_id", "is required")
		} else if !strings.Contains(id, "{{") {
			if err := validation.Reference(ctx, "to.user_id", "user", id); err != nil {
				return err
			}
		}
	case "field":
		valid, err := pointsToReader(ctx, validation.Fields, automation.Text(to, "field"))
		if err != nil {
			return err
		}
		if !valid {
			validation.Problem("to.field", "must be a user, phone or record field, or one of those of a referenced record")
		}
	default:
		validation.Problem("to.type", "must be phone, user, field or record")
	}
	fallback, declared := to["fallback"].(map[string]any)
	switch {
	case !first || to["fallback"] == nil:
		return nil
	case fallback["fallback"] != nil:
		validation.Problem("to.fallback", "cannot have its own fallback")
		return nil
	case !declared:
		validation.Problem("to.type", "must be phone, user, field or record")
		return nil
	}
	return checkReader(ctx, validation, fallback, false)
}
