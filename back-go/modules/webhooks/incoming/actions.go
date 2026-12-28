package incoming

import (
	"context"
	"log/slog"
	"maps"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/assignment"
	"aphel/contracts/webhooks"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	created = "created"
	updated = "updated"
	source  = "incoming_webhook"
)

type fieldProblem struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type cause int

const (
	mapped cause = iota
	denied
	broken
)

type problem struct {
	kind    cause
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Fields  []fieldProblem `json:"fields"`
}

type outcome struct {
	Index      int                 `json:"index"`
	Type       webhooks.ActionKind `json:"type"`
	Status     status              `json:"status"`
	Operation  *string             `json:"operation"`
	RecordType *string             `json:"record_type"`
	RecordID   *string             `json:"record_id"`
	Error      *problem            `json:"error"`
}

type execution struct {
	content any
	records []any
}

func problemOf(ctx context.Context, err error) *problem {
	known := fault.From(err)
	found := &problem{Code: known.CodeName(), Message: known.Public(), Fields: []fieldProblem{}}
	switch known.Kind {
	case fault.Validation, fault.NotFound, fault.Conflict:
	case fault.Forbidden, fault.Unauthorized:
		if found.kind = denied; known.Code == "" {
			found.Code = "permission_denied"
		}
	default:
		slog.ErrorContext(ctx, "incoming webhook action failed", "error", err)
		return &problem{kind: broken, Code: internalCode, Message: internalMessage, Fields: []fieldProblem{}}
	}
	for _, field := range known.Fields {
		found.Fields = append(found.Fields, fieldProblem{field.Field, field.Message})
	}
	return found
}

func forbidden(message string) error { return fault.New(fault.Forbidden, "", message) }

func invalid(message string) error { return fault.New(fault.Validation, "", message) }

func (e *execution) attempt(ctx context.Context, action *webhooks.WebhookAction, done *outcome) *refusal {
	id, operation, found := e.run(ctx, action)
	if found != nil {
		done.Status, done.Error = failed, found
		return refusalOf(done.Index, action, found)
	}
	done.Status, done.Operation, done.RecordType, done.RecordID = succeeded, &operation, &action.RecordType, &id
	e.records = append(e.records, map[string]any{"id": id, "record_type": action.RecordType, "operation": operation})
	return nil
}

func (e *execution) run(ctx context.Context, action *webhooks.WebhookAction) (id, operation string, found *problem) {
	entity, set, err := writableTo(ctx, action.RecordType)
	if err != nil {
		return "", "", problemOf(ctx, err)
	}
	body, custom := record.Values{}, record.Values{}
	for key, written := range action.Fields {
		known := editable(set, key)
		if known == nil {
			return "", "", problemOf(ctx, forbidden("field "+key+" is not editable"))
		}
		mapping, err := parseExpression(written)
		if err != nil {
			return "", "", &problem{Code: "mapping_failed", Message: err.Error(), Fields: []fieldProblem{{key, "invalid mapping"}}}
		}
		value, present := mapping.evaluate(map[string]any{"payload": e.content, "actions": e.records})
		switch {
		case present && known.Custom():
			custom[key] = value
		case present:
			body[key] = value
		}
	}
	id, operation, err = save(ctx, entity, set, action, body, custom)
	if err != nil {
		return "", "", problemOf(ctx, err)
	}
	return id, operation, nil
}

func writableTo(ctx context.Context, kind string) (*record.Entity, *fields.Set, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, nil, err
	}
	entity := registry.Find(kind)
	if !creatable(scope, entity) {
		return nil, nil, forbidden("the target entity is unavailable")
	}
	set, err := fields.VisibleTo(ctx, scope, entity)
	return entity, set, err
}

func save(ctx context.Context, entity *record.Entity, set *fields.Set, action *webhooks.WebhookAction, body, custom record.Values) (id, operation string, err error) {
	existing := ""
	if action.Type == webhooks.UpsertRecord {
		if existing, err = findExisting(ctx, entity, set, action, body, custom); err != nil {
			return "", "", err
		}
	}
	_, owned := body[ownerField]
	rule := action.AssignmentRuleID
	if existing != "" || owned {
		rule = nil
	}
	if rule != nil && editable(set, ownerField) == nil {
		return "", "", forbidden("the owner field is not editable")
	}
	routed := maps.Clone(custom)
	maps.Copy(routed, body)
	if len(custom) > 0 {
		body[fields.CustomPrefix] = custom
	}
	if rule != nil {
		assigned, err := createAssigned(ctx, *rule, entity.Type, routed, body)
		if err != nil {
			return "", "", err
		}
		if assigned != nil {
			return assigned.ID, created, nil
		}
	}
	input, err := records.InputFrom(body)
	if err != nil {
		return "", "", err
	}
	if existing != "" {
		return existing, updated, records.Update(ctx, entity, existing, input)
	}
	id, err = records.Create(ctx, entity, input)
	return id, created, err
}

func findExisting(ctx context.Context, entity *record.Entity, set *fields.Set, action *webhooks.WebhookAction, body, custom record.Values) (string, error) {
	if action.MatchField == nil {
		return "", invalid("upsert requires a match field")
	}
	key := *action.MatchField
	if !matching(set, key) {
		return "", invalid("upsert requires a unique editable match field")
	}
	value := body[key]
	if value == nil {
		value = custom[key]
	}
	if written, isText := value.(string); value == nil || isText && strings.TrimSpace(written) == "" {
		return "", invalid("the match value is required")
	}
	found, _, err := query.List(ctx, entity, &query.Query{Filter: query.Where(key, query.Eq, value), Sort: []query.Sort{{Field: "id"}}, Limit: 2})
	switch {
	case err != nil || len(found) == 0:
		return "", err
	case len(found) > 1:
		return "", fault.New(fault.Conflict, "", "the match field identified multiple visible records")
	}
	return found[0], nil
}

func createAssigned(ctx context.Context, rule, recordType string, values, body record.Values) (*change.Ref, error) {
	selector, err := assignment.SelectorOf(ctx)
	if err != nil {
		return nil, err
	}
	if selector == nil {
		return nil, invalid("assignment is unavailable")
	}
	usable, err := selector.Usable(ctx, rule, recordType)
	if err != nil {
		return nil, err
	}
	if !usable {
		return nil, invalid("assignment rule is unavailable")
	}
	return selector.Create(ctx, assignment.Creation{
		Rule: rule, RecordType: recordType, Values: values, Body: body, OwnerField: ownerField, Source: source, IdempotencyKey: clock.NewID(),
	})
}
