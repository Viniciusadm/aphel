package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"aphel/contracts/ai"
	"aphel/fields"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

type updateInput struct {
	Type    string         `json:"record_type"`
	ID      string         `json:"id"`
	Changes map[string]any `json:"changes"`
}

type plannedUpdate struct {
	kind  *opened
	id    string
	title string
	body  record.Values
	lines []string
}

func (t *toolbox) plan(ctx context.Context, wanted *updateInput) (*plannedUpdate, error) {
	kind, err := openType(ctx, wanted.Type)
	if err != nil {
		return nil, err
	}
	id, values, err := kind.load(ctx, wanted.ID)
	if err != nil {
		return nil, err
	}
	if len(wanted.Changes) == 0 {
		return nil, invalid("changes is empty")
	}
	planned := &plannedUpdate{kind: kind, id: id, title: id, body: record.Values{}}
	custom := record.Values{}
	var problems []string
	for _, key := range slices.Sorted(maps.Keys(wanted.Changes)) {
		known, value, problem := t.changed(kind.fields, key, wanted.Changes[key])
		if problem != "" {
			problems = append(problems, problem)
			continue
		}
		old := known.of(values)
		if reflect.DeepEqual(old, value) {
			continue
		}
		planned.lines = append(planned.lines, fmt.Sprintf("• %s: %s → %s", known.Label, known.shownIn(t.phrases, old, t.people), known.shownIn(t.phrases, value, t.people)))
		if known.Custom() {
			custom[known.Key] = value
		} else {
			planned.body[known.Key] = value
		}
	}
	if problems != nil {
		return nil, invalid("%s", strings.Join(problems, "; "))
	}
	if len(custom) > 0 {
		planned.body[fields.CustomPrefix] = custom
	}
	switch title := kind.titleOf(values).(type) {
	case nil:
	case string:
		planned.title = title
	default:
		planned.title = ai.Written(title)
	}
	return planned, nil
}

func (t *toolbox) changed(known *knownFields, key string, written any) (found *knownField, value any, problem string) {
	if slices.Contains(known.sensitive, key) {
		return nil, nil, key + ": this field holds sensitive data and can only be changed in Aphel"
	}
	if found = known.find(key); found == nil {
		return nil, nil, key + ": unknown field or not visible to the user; call describe_fields"
	}
	if !found.editable {
		return nil, nil, found.Label + ": the user cannot change this field"
	}
	value, err := found.coerce(written, t.people)
	if err != nil {
		return nil, nil, found.Label + ": " + err.Error()
	}
	return found, value, ""
}

func (t *toolbox) proposeUpdate(ctx context.Context, input json.RawMessage) (*proposal, error) {
	wanted, err := read[updateInput](input)
	if err != nil {
		return nil, err
	}
	planned, err := t.plan(ctx, &wanted)
	if err != nil {
		return nil, err
	}
	if len(planned.lines) == 0 {
		return nil, invalid("every value is already the one asked for; nothing to change")
	}
	content, err := payload.Encode(map[string]any{"record_type": planned.kind.Type, "id": planned.id, "changes": wanted.Changes})
	return &proposal{
		tool: updateTool, input: content, summary: strings.ReplaceAll(t.phrases.changeRecord, "{record}", planned.title) + "\n" + strings.Join(planned.lines, "\n"),
	}, err
}

func (t *toolbox) applyUpdate(ctx context.Context, content json.RawMessage) error {
	wanted, err := read[updateInput](content)
	if err != nil {
		return err
	}
	planned, err := t.plan(ctx, &wanted)
	if err != nil || len(planned.body) == 0 {
		return err
	}
	input, err := records.InputFrom(planned.body)
	if err != nil {
		return err
	}
	return records.Update(ctx, planned.kind.Entity, planned.id, input)
}
