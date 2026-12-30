package email

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	contract "aphel/contracts/email"
	"aphel/fault"
	"aphel/record"
)

const (
	mostActionFiles = 5
	usualField      = "email"
	ownerField      = "owner_id"
)

func emailable(entity *record.Entity) bool {
	return entity.Custom != nil || slices.Contains([]string{crm.Contact, crm.Company, crm.Deal}, entity.Type)
}

var triggers = []any{
	automation.OnRecordEvent(contract.EventReceived, "E-mail recebido", "An e-mail linked to the record was received in a connected mailbox", emailable),
	automation.OnRecordEvent(eventSent, "E-mail enviado", "An e-mail linked to the record was sent from a connected mailbox", emailable),
	automation.OnRecordEvent(contract.EventOpened, "E-mail aberto", "A tracked e-mail linked to the record was opened for the first time", emailable),
	automation.OnRecordEvent(contract.EventClicked, "Link de e-mail clicado", "A link of a tracked e-mail linked to the record was clicked for the first time", emailable),
	automation.OnRecordEvent(contract.EventBounced, "E-mail devolvido", "An e-mail linked to the record bounced", emailable),
}

type shape = map[string]any

func recipientShape(kind string, value shape) shape {
	return shape{"type": "object", "properties": shape{"type": shape{"const": kind}, kind: value}, "required": []string{"type", kind}}
}

var sendOwnerEmail = &automation.Action{
	Key: "send_owner_email", Label: "Enviar e-mail pela caixa do responsável", Description: ownerEmailDescription,
	Config: shape{"type": "object", "additionalProperties": false, "properties": shape{
		"to": shape{"type": "array", "maxItems": mostRecipients, "items": shape{"oneOf": []shape{
			recipientShape("field", shape{"type": "string"}), recipientShape("address", shape{"type": "string", "format": "email"}),
		}}},
		"template_id": shape{"type": "string", "format": "uuid"}, "subject": shape{"type": "string", "maxLength": longestSubject},
		"body": shape{"type": "string"}, "tracking": shape{"type": "boolean"},
		"attachments": shape{"type": "array", "maxItems": mostActionFiles, "items": shape{"type": "string"}},
	}},
	Supports: emailable,
	Permissions: func(entity *record.Entity, _ map[string]any) []access.Permission {
		return []access.Permission{canSend, entity.Read}
	},
	Check: checkOwnerEmail,
	Describe: func(_ context.Context, step *automation.Step, config map[string]any) (any, error) {
		return map[string]any{"owner_id": step.Value(ownerField), "recipients": len(actionRecipients(step, config))}, nil
	},
	Execute: runOwnerEmail,
}

func templated(text string) bool { return strings.Contains(text, "{{") }

func checkOwnerEmail(_ context.Context, validation *automation.Validation, config map[string]any) error {
	validation.OnlyKeys(config, "to", "template_id", "subject", "body", "tracking", "attachments")
	checkList(validation, config, "to", mostRecipients, "recipients", func(path string, item any) {
		written, _ := item.(map[string]any)
		switch written["type"] {
		case "address":
			address, _ := written["address"].(string)
			if _, problem := contract.NormalizeAddress(address); problem != "" && !templated(address) {
				validation.Problem(path, "must have a valid e-mail address")
			}
		case "field":
			if key, _ := written["field"].(string); validation.Fields.Active(key) == nil {
				validation.Problem(path, "must reference a readable field")
			}
		default:
			validation.Problem(path, "must be field or address")
		}
	})
	checkContent(validation, config)
	checkList(validation, config, "attachments", mostActionFiles, "file ids", func(path string, item any) {
		id, _ := item.(string)
		if _, valid := clock.ParseID(strings.TrimSpace(id)); !valid && !templated(id) {
			validation.Problem(path, "must be a file id or a template")
		}
	})
	if _, known := config["tracking"].(bool); !known && config["tracking"] != nil {
		validation.Problem("tracking", "must be a boolean")
	}
	return nil
}

func checkContent(validation *automation.Validation, config map[string]any) {
	template, subject, body := automation.Text(config, "template_id"), automation.Text(config, "subject"), automation.Text(config, "body")
	if _, valid := clock.ParseID(template); template != "" && !valid {
		validation.Problem("template_id", "must be a UUID")
	}
	if template == "" && (subject == "" || body == "") {
		validation.Problem("", "requires template_id or subject and body")
	}
	if utf8.RuneCountInString(subject) > longestSubject {
		validation.Problem("subject", fmt.Sprintf("must have at most %d characters", longestSubject))
	}
	if len(body) > longestTemplate {
		validation.Problem("body", fmt.Sprintf("must have at most %d bytes", longestTemplate))
	}
}

func checkList(validation *automation.Validation, config map[string]any, key string, most int, what string, check func(path string, item any)) {
	if config[key] == nil {
		return
	}
	items, list := config[key].([]any)
	if !list || len(items) > most {
		validation.Problem(key, fmt.Sprintf("must be a list of at most %d %s", most, what))
		return
	}
	for index, item := range items {
		check(fmt.Sprintf("%s.%d", key, index), item)
	}
}

func actionRecipients(step *automation.Step, config map[string]any) []contract.Address {
	specs, _ := config["to"].([]any)
	if len(specs) == 0 {
		specs = []any{map[string]any{"type": "field", "field": usualField}}
	}
	found := []contract.Address{}
	add := func(written any) {
		text, _ := written.(string)
		address, problem := contract.NormalizeAddress(text)
		if problem == "" && !slices.ContainsFunc(found, func(known contract.Address) bool { return known.Address == address }) {
			found = append(found, contract.Address{Address: address})
		}
	}
	for _, spec := range specs {
		written, _ := spec.(map[string]any)
		switch written["type"] {
		case "address":
			add(written["address"])
		case "field":
			key, named := written["field"].(string)
			if !named {
				key = usualField
			}
			value := step.Value(key)
			many, list := value.([]any)
			if !list {
				many = []any{value}
			}
			for _, one := range many {
				add(one)
			}
		}
	}
	return found[:min(len(found), mostRecipients)]
}

func runOwnerEmail(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
	ownerID, _ := step.Value(ownerField).(string)
	if ownerID == "" {
		return nil, fault.New(fault.Validation, "", "the record has no owner")
	}
	to := actionRecipients(step, config)
	if len(to) == 0 {
		return map[string]any{"sent": false, "reason": "no_recipients"}, nil
	}
	if err := access.Require(ctx, canSend); err != nil {
		return nil, err
	}
	command := &contract.Send{
		To: to, Record: &contract.RecordInput{Type: step.Record.Type, ID: step.Record.ID}, Subject: optional(automation.Text(config, "subject")),
		HTML: optional(automation.Text(config, "body")), TemplateID: optional(automation.Text(config, "template_id")),
	}
	if tracking, known := config["tracking"].(bool); known {
		command.Tracking = &tracking
	}
	attached, _ := config["attachments"].([]any)
	for _, item := range attached {
		id, _ := item.(string)
		if id = strings.TrimSpace(id); id != "" && len(command.Attachments) < mostActionFiles {
			command.Attachments = append(command.Attachments, id)
		}
	}
	message, err := sendAs(ctx, ownerID, command)
	if err != nil {
		return nil, err
	}
	return map[string]any{"sent": true, "email_id": message.ID, "owner_id": ownerID, "recipients": len(to)}, nil
}
