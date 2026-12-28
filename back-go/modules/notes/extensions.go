package notes

import (
	"context"
	"encoding/json"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/ai"
	"aphel/contracts/automation"
	"aphel/contracts/followers"
	"aphel/contracts/notes"
	"aphel/contracts/notifications"
	"aphel/contracts/webhooks"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/files"
	"aphel/mail"
	"aphel/module"
	"aphel/record"
	"aphel/text"
)

const (
	mention = "note_mention"

	contextNotes  = 10
	contextLength = 600
)

var purged = &record.Hooks{
	Priority: module.UsualPriority,
	Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
		return deleteOfRecord(ctx, tx, subject)
	},
}

var loader = &webhooks.Loader{Resource: noteType, Load: func(ctx context.Context, id string) (any, error) { return get(ctx, id) }}

func subjectOf(payload json.RawMessage) *change.Ref {
	subject, err := files.ParseRecord(notifications.PayloadText(payload, "record_type"), notifications.PayloadText(payload, "record_id"))
	if err != nil {
		return nil
	}
	return &subject
}

func isPrivate(event *change.Event) bool {
	return notifications.PayloadText(event.Payload, "visibility") == string(notes.Private)
}

var followedSource = &followers.Source{
	Key:     "notes",
	Accepts: func(event string) bool { return event == eventCreated },
	Signal: func(event *change.Event) *followers.Followed {
		if isPrivate(event) {
			return nil
		}
		signal := &followers.Followed{
			Headline: field.Localized("{{actor}} added a note to a record you follow", "{{actor}} adicionou uma nota a um registro que você segue"),
		}
		if subject := subjectOf(event.Payload); subject != nil {
			signal.Targets = []change.Ref{*subject}
		}
		return signal
	},
	Visible: func(ctx context.Context, recipient string, event *change.Event) (bool, error) {
		app, err := module.From(ctx)
		if err != nil {
			return false, err
		}
		scope, err := app.LoadScope(ctx, recipient)
		if err != nil || scope == nil || !scope.Has(canRead) || event.Record == nil {
			return false, err
		}
		return isTeamNote(ctx, event.Record.ID)
	},
}

var mentionKind = notifications.Definition{Kind: mention, Channels: notifications.Channels, EmailByDefault: true, PushByDefault: true}

var mentionTexts = &notifications.Texts{
	Headline: func(view *notifications.View, actor string, locale mail.Locale) (string, bool) {
		return actor + locale.Pick(" mencionou você em uma nota", " mentioned you in a note"), view.Kind == mention
	},
	Notice: func(view *notifications.View, locale mail.Locale) (string, bool) {
		return locale.Pick("A nota está em um registro que você não pode acessar. Peça acesso a quem mencionou você.",
			"The note is on a record you cannot access. Ask the person who mentioned you for access."), view.Kind == mention && view.Record == nil
	},
}

var mentionSource = &notifications.Source{
	Key:     "notes.mentions",
	Accepts: func(event string) bool { return event == eventCreated || event == eventUpdated },
	Intents: mentionIntents,
}

func mentionIntents(ctx context.Context, circumstances *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
	var written struct {
		Mentioned []string `json:"mentioned_user_ids"`
	}
	subject := subjectOf(event.Payload)
	if json.Unmarshal(event.Payload, &written) != nil || isPrivate(event) || subject == nil {
		return nil, nil
	}
	var intents []notifications.Intent
	for _, userID := range written.Mentioned {
		intent := notifications.Intent{Recipient: userID, Kind: mention, DedupeKey: notifications.EventKey(event, mention)}
		readable, err := circumstances.Directory.CanRead(ctx, userID, *subject)
		if err != nil {
			return nil, err
		}
		if intent.Data = map[string]any{"restricted": !readable}; readable {
			summary, err := circumstances.Directory.RecordSummary(ctx, *subject)
			if err != nil {
				return nil, err
			}
			if intent.Record = subject; summary != nil {
				intent.Title = summary.Title
			}
		}
		intents = append(intents, intent)
	}
	return intents, nil
}

var contextSource = &ai.ContextSource{
	Key:     "notes.recent",
	Applies: func(kind string) bool { return kind != noteType },
	Sections: func(ctx context.Context, request *ai.ContextRequest) ([]ai.Section, error) {
		found, _, err := list(ctx, listQuery{RecordType: request.Type, RecordID: request.ID}, 0, contextNotes)
		if err != nil {
			return nil, err
		}
		section := ai.Section{Key: "recent_notes"}
		recent := []any{}
		for _, one := range found {
			entry := map[string]any{"date": one.CreatedAt, "body": text.Truncate(one.Body, contextLength)}
			if request.Personal && one.Author != nil {
				entry["author"] = one.Author.Name
			}
			recent = append(recent, entry)
			section.Sources = append(section.Sources, ai.Source{Type: noteType, ID: one.ID})
		}
		section.Data = recent
		return []ai.Section{section}, nil
	},
}

var noteCreated = &automation.Trigger{
	Key: eventCreated, Label: "Nota criada", Description: "A note was added to a record of the automation type",
	Supports: func(entity *record.Entity) bool { return automation.Automatable(entity) && entity.Type != "tasks.task" },
	Listens:  func(event string) bool { return event == eventCreated },
	Candidates: func(ctx context.Context, event *change.Event) ([]automation.Candidate, error) {
		moment := automation.MomentOf(eventCreated, event)
		members := map[string]any{}
		if event.Record != nil && json.Unmarshal(event.Payload, &members) == nil {
			members["note_id"] = event.Record.ID
			moment.Payload, _ = json.Marshal(members)
		}
		parents, err := automation.ParentRecords(ctx, event.Payload, false)
		candidates := make([]automation.Candidate, len(parents))
		for index, parent := range parents {
			candidates[index] = automation.Candidate{Record: parent, Moment: moment}
		}
		return candidates, err
	},
}

var createNote = &automation.Action{
	Key: automation.CreateNote, Label: "Criar nota",
	Description: "Adds a Markdown note to the record (the parent record when the automation runs on tasks)",
	Config: map[string]any{
		"type": "object", "properties": map[string]any{"body": map[string]any{"type": "string", "maxLength": automation.LongestBody}},
		"required": []string{"body"}, "additionalProperties": false,
	},
	Supports:    automation.Automatable,
	Permissions: func(*record.Entity, map[string]any) []access.Permission { return []access.Permission{canCreate} },
	Check: func(_ context.Context, validation *automation.Validation, config map[string]any) error {
		validation.OnlyKeys(config, "body")
		validation.RequiredText(config, "body", automation.LongestBody)
		return nil
	},
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		body := automation.Text(config, "body")
		if body == "" {
			return nil, fault.New(fault.Validation, "", "the note body is empty")
		}
		parent, err := step.Parent(ctx)
		if err != nil {
			return nil, err
		}
		if parent == nil {
			return nil, fault.New(fault.Validation, "", "the activity is not linked to a record")
		}
		created, err := create(ctx, notes.New{RecordType: parent.Type, RecordID: parent.ID, Body: body})
		if err != nil {
			return nil, err
		}
		return map[string]any{"note_id": created.ID}, nil
	},
}
