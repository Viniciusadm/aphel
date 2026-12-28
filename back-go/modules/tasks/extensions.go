package tasks

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/contracts/followers"
	"aphel/contracts/notifications"
	"aphel/contracts/tasks"
	"aphel/contracts/webhooks"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/mail"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	noticeAssigned = "task_assigned"

	contextTasks       = 10
	contextDescription = 400
	contextAttached    = 1500
)

var purged = &record.Hooks{
	Priority: module.UsualPriority,
	Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
		return unlink(ctx, tx, subject)
	},
}

var loader = &webhooks.Loader{Resource: kind, Load: func(ctx context.Context, id string) (any, error) { return get(ctx, id) }}

type eventPayload struct {
	RecordType string         `json:"record_type"`
	RecordID   string         `json:"record_id"`
	Links      []tasks.Link   `json:"links"`
	Changes    []change.Field `json:"changes"`
	DueAt      *string        `json:"due_at"`
}

func readPayload(event *change.Event) (found eventPayload) {
	_ = json.Unmarshal(event.Payload, &found)
	return found
}

var followedSource = &followers.Source{
	Key:     "tasks",
	Accepts: func(event string) bool { return event == eventCreated },
	Signal: func(event *change.Event) *followers.Followed {
		if event.Record == nil {
			return nil
		}
		written := readPayload(event)
		signal := &followers.Followed{
			Required: []change.Ref{*event.Record}, BodyField: &followers.BodyField{Record: *event.Record, Field: titleField},
			Headline: field.Localized("{{actor}} added a task to a record you follow", "{{actor}} adicionou uma tarefa a um registro que você segue"),
		}
		if title := notifications.PayloadText(event.Payload, titleField); title != "" {
			signal.Body = &title
		}
		for _, link := range append([]tasks.Link{{RecordType: written.RecordType, RecordID: written.RecordID}}, written.Links...) {
			if subject := parentRef(link.RecordType, link.RecordID); subject != nil && !slices.Contains(signal.Targets, *subject) {
				signal.Targets = append(signal.Targets, *subject)
			}
		}
		return signal
	},
}

func noticeKind(key string) notifications.Definition {
	return notifications.Definition{Kind: key, Channels: notifications.Channels, EmailByDefault: true, PushByDefault: true}
}

var assignedSource = &notifications.Source{
	Key:     "tasks.assigned",
	Accepts: func(event string) bool { return event == eventCreated || event == eventUpdated },
	Intents: func(_ context.Context, _ *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
		written, owner := readPayload(event), notifications.PayloadText(event.Payload, ownerField)
		if event.Type == eventUpdated {
			owner = ""
			for _, changed := range written.Changes {
				if changed.Field == ownerField {
					owner, _ = changed.New.(string)
				}
			}
		}
		if owner == "" || notifications.PayloadText(event.Payload, statusField) != string(open) {
			return nil, nil
		}
		return []notifications.Intent{{
			Recipient: owner, Kind: noticeAssigned, Title: notifications.PayloadText(event.Payload, titleField), DedupeKey: notifications.EventKey(event, noticeAssigned),
			Record: event.Record, Data: map[string]any{dueField: written.DueAt},
		}}, nil
	},
}

var noticeTexts = &notifications.Texts{
	Headline: func(view *notifications.View, actor string, locale mail.Locale) (string, bool) {
		switch {
		case view.Kind == noticeAssigned:
			return actor + locale.Pick(" atribuiu uma tarefa a você", " assigned you a task"), true
		case view.Kind != tasks.NoticeTaskDue:
			return "", false
		case view.Text("window") == "today":
			return locale.Pick("Você tem uma tarefa que vence hoje", "You have a task due today"), true
		case view.Text("window") == "reminder":
			return reminderHeadline(view, locale), true
		}
		return locale.Pick("Você tem uma tarefa que vence em até 1 hora", "You have a task due within 1 hour"), true
	},
	DefaultPath: func(view *notifications.View) (string, bool) { return "/tasks", view.Kind == tasks.NoticeTaskDue },
}

func reminderHeadline(view *notifications.View, locale mail.Locale) string {
	found, _ := number(view.Data["minutes_before"])
	minutes := int(found.IntPart())
	lead := func(count int, one, many string) string {
		unit := many
		if count == 1 {
			unit = one
		}
		return locale.Pick("Sua tarefa vence em ", "Your task is due in ") + strconv.Itoa(count) + " " + unit
	}
	switch {
	case minutes <= 0:
		return locale.Pick("Sua tarefa vence agora", "Your task is due now")
	case minutes%1440 == 0:
		return lead(minutes/1440, locale.Pick("dia", "day"), locale.Pick("dias", "days"))
	case minutes%60 == 0:
		return lead(minutes/60, locale.Pick("hora", "hour"), locale.Pick("horas", "hours"))
	}
	return lead(minutes, locale.Pick("minuto", "minute"), locale.Pick("minutos", "minutes"))
}

var contextSource = &ai.ContextSource{Key: "tasks.recent", Applies: func(subject string) bool { return subject != kind }, Sections: contextSections}

func contextSections(ctx context.Context, request *ai.ContextRequest) ([]ai.Section, error) {
	items, _, err := list(ctx, listQuery{RecordType: &request.Type, RecordID: &request.ID}, &query.Query{Limit: contextTasks})
	if err != nil {
		return nil, err
	}
	known, err := payload.Encode(tasks.ActivityResponse{})
	if err != nil {
		return nil, err
	}
	var own map[string]any
	if err := json.Unmarshal(known, &own); err != nil {
		return nil, err
	}
	section, recent := ai.Section{Key: "recent_activities"}, []any{}
	for _, item := range items {
		projected := map[string]any{}
		for _, key := range []string{titleField, statusField, priorityField, dueField, completedField} {
			if value, visible := item[key]; visible {
				projected[key] = value
			}
		}
		if description := written(item, descriptionField); description != "" {
			projected[descriptionField] = text.Truncate(description, contextDescription)
		}
		for key, value := range item {
			if _, native := own[key]; !native {
				if attached, ok := value.(map[string]any); ok {
					projected[key] = capped(attached)
				}
			}
		}
		if source, ok := ai.SourceOf(kind, item); ok {
			section.Sources = append(section.Sources, source)
		}
		cleaned, err := request.Clean(ctx, kind, projected)
		if err != nil {
			return nil, err
		}
		recent = append(recent, cleaned)
	}
	section.Data = recent
	return []ai.Section{section}, nil
}

func capped(value any) any {
	switch known := value.(type) {
	case string:
		return text.Truncate(known, contextAttached)
	case []any:
		short := make([]any, len(known))
		for index := range known {
			short[index] = capped(known[index])
		}
		return short
	case map[string]any:
		short := map[string]any{}
		for key, inner := range known {
			if !slices.ContainsFunc([]string{"phone", "email", "url", "file_id"}, func(part string) bool { return strings.Contains(key, part) }) {
				short[key] = capped(inner)
			}
		}
		return short
	}
	return value
}

var taskCompleted = &automation.Trigger{
	Key: eventCompleted, Label: "Atividade concluída",
	Description: "An activity was completed; on tasks it runs for the activity itself, on other types for the records the activity is linked to",
	Supports:    automation.Automatable,
	Listens:     func(event string) bool { return event == eventCompleted },
	Candidates: func(ctx context.Context, event *change.Event) ([]automation.Candidate, error) {
		if event.Record == nil {
			return nil, nil
		}
		moment, members := automation.MomentOf(eventCompleted, event), map[string]any{}
		if json.Unmarshal(event.Payload, &members) == nil {
			members["activity_id"] = event.Record.ID
			moment.Payload, _ = json.Marshal(members)
		}
		parents, err := automation.ParentRecords(ctx, event.Payload, true)
		candidates := []automation.Candidate{{Record: *event.Record, Moment: moment}}
		for _, parent := range parents {
			candidates = append(candidates, automation.Candidate{Record: parent, Moment: moment})
		}
		return candidates, err
	},
}

var createTask = &automation.Action{
	Key: automation.CreateTask, Label: "Criar tarefa",
	Description: "Creates a task linked to the record; the assignee defaults to the record owner and the due date is relative (`due_in`: 30m, 2h, 2d, 1w) or a template (`due_at`)",
	Config: map[string]any{
		"type": "object", "required": []string{titleField}, "additionalProperties": false,
		"properties": map[string]any{
			titleField:       map[string]any{"type": "string", "maxLength": automation.LongestTitle},
			descriptionField: shape("string", ""),
			typeField:        shape("string", "uuid"),
			"assignee":       automation.UserSchema(),
			"due_in":         map[string]any{"type": "string", "examples": []string{"2d", "4h"}},
			dueField:         map[string]any{"type": "string", "examples": []string{"{{now + 2d}}"}},
			priorityField:    map[string]any{"enum": automaticPriorities},
			"link_to_record": map[string]any{"type": "boolean", "default": true},
		},
	},
	Supports:    automation.Automatable,
	RetrySafe:   func(map[string]any) bool { return true },
	Permissions: func(*record.Entity, map[string]any) []access.Permission { return []access.Permission{crm.CreateTasks} },
	Check:       checkCreateTask,
	Describe: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		planned, err := plannedTask(ctx, step, config)
		if err != nil {
			return nil, err
		}
		described := map[string]any{titleField: planned.Title, ownerField: planned.OwnerID, dueField: planned.DueAt, "record": nil}
		if planned.RecordID != nil {
			described["record"] = tasks.Link{RecordType: *planned.RecordType, RecordID: *planned.RecordID}
		}
		return described, nil
	},
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		planned, err := plannedTask(ctx, step, config)
		if err != nil {
			return nil, err
		}
		id, err := createOnce(ctx, step, inputOf(planned))
		return map[string]any{"activity_id": id}, err
	},
}

var automaticPriorities = []string{string(low), string(normal), string(high)}

func checkCreateTask(ctx context.Context, validation *automation.Validation, config map[string]any) error {
	known := len(validation.Problems)
	validation.OnlyKeys(config, titleField, descriptionField, typeField, "assignee", "due_in", dueField, priorityField, "link_to_record")
	if len(validation.Problems) > known {
		return nil
	}
	validation.RequiredText(config, titleField, automation.LongestTitle)
	validation.OptionalText(config, descriptionField, automation.LongestBody)
	dueIn, priority := automation.Text(config, "due_in"), automation.Text(config, priorityField)
	if dueIn != "" {
		if _, valid := automation.ParseOffset(dueIn); !valid {
			validation.Problem("due_in", automation.OffsetProblem)
		}
		if automation.Text(config, dueField) != "" {
			validation.Problem(dueField, "use either due_in or due_at")
		}
	}
	if priority != "" && !slices.Contains(automaticPriorities, priority) {
		validation.Problem(priorityField, "must be low, normal or high")
	}
	if id := automation.Text(config, typeField); id != "" {
		if err := validation.Reference(ctx, typeField, tasks.ActivityType, id); err != nil {
			return err
		}
	}
	return validation.User(ctx, config["assignee"], "assignee")
}

func plannedTask(ctx context.Context, step *automation.Step, config map[string]any) (*tasks.Draft, error) {
	assignee := config["assignee"]
	if assignee == nil {
		assignee = map[string]any{"type": "record_owner"}
	}
	owner, err := step.User(assignee)
	if err != nil {
		return nil, err
	}
	planned := &tasks.Draft{NewTask: tasks.NewTask{Title: automation.Text(config, titleField), TypeID: automation.Text(config, typeField)}}
	if planned.Title == "" {
		return nil, fault.New(fault.Validation, "", "the task title is empty")
	}
	if utf8.RuneCountInString(planned.Title) > automation.LongestTitle {
		planned.Title = text.Cut(planned.Title, automation.LongestTitle)
	}
	filled := func(text string) *string {
		if text == "" {
			return nil
		}
		return &text
	}
	planned.OwnerID, planned.Description = filled(owner), filled(automation.Text(config, descriptionField))
	planned.Priority, planned.DueAt = filled(automation.Text(config, priorityField)), filled(automation.Text(config, dueField))
	if dueIn := automation.Text(config, "due_in"); dueIn != "" {
		offset, valid := automation.ParseOffset(dueIn)
		if !valid {
			return nil, fault.New(fault.Validation, "", automation.OffsetProblem)
		}
		due := clock.Text(step.Now.Add(offset))
		planned.DueAt = &due
	}
	if linked, given := config["link_to_record"].(bool); given && !linked {
		return planned, nil
	}
	parent, err := step.Parent(ctx)
	if parent != nil {
		planned.RecordType, planned.RecordID = &parent.Type, &parent.ID
	}
	return planned, err
}

func contributions(ctx context.Context, ids []string) (map[string]record.Values, error) {
	items := make([]record.Values, len(ids))
	for index, id := range ids {
		items[index] = record.Values{"id": id}
	}
	if err := records.Show(ctx, entity, items); err != nil {
		return nil, err
	}
	found := make(map[string]record.Values, len(ids))
	for index, id := range ids {
		delete(items[index], "id")
		found[id] = items[index]
	}
	return found, nil
}
