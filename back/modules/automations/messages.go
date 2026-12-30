package automations

import (
	"context"
	"fmt"
	"slices"

	"aphel/change"
	"aphel/contracts/automation"
	"aphel/contracts/notifications"
	"aphel/database"
	"aphel/tenant"
	"aphel/text"
)

const messageSent = "automation.message_sent"

type message struct {
	channel     notifications.Channel
	title       string
	key         string
	label       string
	description string
}

func (m message) action() *automation.Action {
	return &automation.Action{
		Key: m.key, Label: m.label, Description: m.description, Supports: automation.Automatable,
		Config: objectSchema(map[string]any{
			"recipients": map[string]any{"type": "array", "items": automation.UserSchema(), "maxItems": automation.MostRecipients},
			m.title:      map[string]any{"type": "string", "maxLength": automation.LongestTitle},
			"body":       map[string]any{"type": "string", "maxLength": automation.LongestBody},
		}, "recipients", m.title),
		Check: m.check, Execute: m.send,
		Describe: func(_ context.Context, step *automation.Step, config map[string]any) (any, error) {
			recipients, err := recipientsOf(step, config)
			return map[string]any{"recipients": recipients}, err
		},
	}
}

func (m message) check(ctx context.Context, validation *automation.Validation, config map[string]any) error {
	validation.OnlyKeys(config, "recipients", m.title, "body")
	validation.RequiredText(config, m.title, automation.LongestTitle)
	validation.OptionalText(config, "body", automation.LongestBody)
	written, _ := config["recipients"].([]any)
	if len(written) == 0 || len(written) > automation.MostRecipients {
		validation.Problem("recipients", fmt.Sprintf("must have 1 to %d recipients", automation.MostRecipients))
		return nil
	}
	for index, recipient := range written {
		if recipient == nil {
			recipient = map[string]any{}
		}
		if err := validation.User(ctx, recipient, fmt.Sprintf("recipients.%d", index)); err != nil {
			return err
		}
	}
	return nil
}

func recipientsOf(step *automation.Step, config map[string]any) ([]string, error) {
	recipients := []string{}
	written, _ := config["recipients"].([]any)
	for _, recipient := range written {
		id, err := step.User(recipient)
		if err != nil {
			return nil, err
		}
		if id != "" && !slices.Contains(recipients, id) {
			recipients = append(recipients, id)
		}
	}
	return recipients, nil
}

func (m message) send(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
	recipients, err := recipientsOf(step, config)
	sent := map[string]any{"recipients": recipients}
	if err != nil || len(recipients) == 0 {
		return sent, err
	}
	title := automation.Text(config, m.title)
	if title == "" {
		return nil, refused("the message title is empty")
	}
	var body *string
	if written := automation.Text(config, "body"); written != "" {
		body = &written
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return sent, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := change.Publish(ctx, tx, change.Mutation{Record: &step.Record, Type: automation.EventMessage, Payload: map[string]any{
			"automation_id": step.AutomationID, "run_id": step.RunID, "channel": m.channel, "recipients": recipients,
			"title": text.Cut(title, automation.LongestTitle), "body": body,
		}}); err != nil {
			return err
		}
		return change.Audit(ctx, tx, change.Mutation{Record: &step.Record, Type: messageSent})
	})
}

var (
	sendNotification = message{
		channel: notifications.InApp, title: "title", key: automation.SendNotification, label: "Enviar notificação",
		description: "Sends an in-app notification to members of the organization (record owner, fixed users or user fields)",
	}.action()
	sendEmail = message{
		channel: notifications.Email, title: "subject", key: automation.SendEmail, label: "Enviar e-mail para usuário",
		description: "Sends an e-mail to members of the organization through the notification e-mail job",
	}.action()
)
