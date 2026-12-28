package assistant

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	updateTool    = "update_record"
	mostFound     = 20
	mostShown     = 6
	fewestDigits  = 5
	longestInput  = 1_500
	untitledField = "name"
	inputSubject  = "tool input"
)

type toolbox struct {
	ai.Toolbox
	people  members
	phrases *phrases
	locale  string
}

type typeInput struct {
	Type string `json:"record_type"`
}

type recordInput struct {
	Type string `json:"record_type"`
	ID   string `json:"id"`
}

type conditionInput struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    any    `json:"value,default"`
}

type searchInput struct {
	Type       string           `json:"record_type"`
	Text       *string          `json:"text"`
	Conditions []conditionInput `json:"conditions,default"`
	Fields     []string         `json:"fields,default"`
	Limit      *uint64          `json:"limit"`
}

type opened struct {
	*record.Entity
	fields *knownFields
}

func invalid(format string, arguments ...any) error {
	return fault.New(fault.Validation, "", fmt.Sprintf(format, arguments...))
}

func openToolbox(ctx context.Context, locale string) (*toolbox, error) {
	people, err := activeMembers(ctx)
	if err != nil {
		return nil, err
	}
	known, err := ai.Tools(ctx)
	return &toolbox{slices.DeleteFunc(known, func(entry *module.OperationEntry) bool {
		return entry.Spec.Party || entry.Spec.Permission != "" && access.Require(ctx, entry.Spec.Permission) != nil
	}), people, phrasesIn(locale), locale}, err
}

func read[T any](input json.RawMessage) (values T, err error) {
	if err := payload.DecodeValues(input, &values, inputSubject); err != nil {
		return values, invalid("%s", strings.TrimPrefix(fault.From(err).Message, "invalid "+inputSubject+": "))
	}
	return values, nil
}

func openType(ctx context.Context, written string) (*opened, error) {
	entity, enabled, err := module.EnabledEntity(ctx, strings.TrimSpace(written))
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, invalid("unknown record type %s; call list_record_types", written)
	}
	if err := access.Require(ctx, entity.Read); err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return nil, err
	}
	return &opened{entity, fieldsKnown(set)}, nil
}

func (o *opened) load(ctx context.Context, written string) (id string, values map[string]any, err error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return "", nil, invalid("id must be the record id returned by search_records")
	}
	found, err := records.Load(ctx, o.Entity, id)
	if err != nil {
		return "", nil, err
	}
	if found == nil {
		return "", nil, fault.New(fault.NotFound, "", "record not found")
	}
	return id, values, payload.Convert(found, &values)
}

func (o *opened) titleOf(values map[string]any) any {
	if title, given := values[o.Title]; given && o.Title != "" {
		return title
	}
	for _, key := range []string{untitledField, "title", "display_name"} {
		if title, given := values[key]; given {
			return title
		}
	}
	return nil
}

func (t *toolbox) run(ctx context.Context, name string, input json.RawMessage) (any, *proposal, error) {
	switch name {
	case "list_record_types":
		answer, err := t.recordTypes(ctx)
		return answer, nil, err
	case "describe_fields":
		answer, err := describeFields(ctx, input)
		return answer, nil, err
	case "search_records":
		answer, err := t.search(ctx, input)
		return answer, nil, err
	case "get_record":
		answer, err := t.get(ctx, input)
		return answer, nil, err
	case updateTool:
		made, err := t.proposeUpdate(ctx, input)
		return nil, made, err
	}
	entry := cmp.Or(t.Named(name), t.Find(name))
	if entry == nil {
		return nil, nil, invalid("there is no tool called %s", name)
	}
	if entry.Spec.Effect == module.Reads {
		answer, err := entry.Invoke(ctx, input)
		return answer, nil, err
	}
	label := cmp.Or(entry.Spec.Labels.In(t.locale), entry.Spec.Description)
	return nil, &proposal{
		tool: entry.Key, input: input, summary: strings.ReplaceAll(t.phrases.runTool, "{tool}", label) + "\n" + text.Truncate(listedInput(input), longestInput),
	}, nil
}

func (t *toolbox) execute(ctx context.Context, tool string, input json.RawMessage) error {
	if tool == updateTool {
		return t.applyUpdate(ctx, input)
	}
	known, err := ai.Tools(ctx)
	if err != nil {
		return err
	}
	entry := known.Find(tool)
	if entry == nil || entry.Spec.Party {
		return invalid("the tool %s is no longer available", tool)
	}
	_, err = entry.Invoke(ctx, input)
	return err
}

func listedInput(input json.RawMessage) string {
	var values map[string]any
	if payload.Decode(input, &values) != nil || values == nil {
		return string(input)
	}
	lines := make([]string, 0, len(values))
	for key, value := range values {
		written, plain := value.(string)
		if !plain {
			written = ai.Written(value)
		}
		lines = append(lines, key+": "+written)
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

func (t *toolbox) recordTypes(ctx context.Context) (any, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	types := []map[string]any{}
	for _, entity := range registry.All() {
		_, enabled, err := module.EnabledEntity(ctx, entity.Type)
		if err != nil {
			return nil, err
		}
		if enabled && scope.Has(entity.Read) {
			types = append(types, map[string]any{"record_type": entity.Type, "name": entity.Plural(t.locale), "can_update": entity.Update != "" && scope.Has(entity.Update)})
		}
	}
	slices.SortStableFunc(types, func(left, right map[string]any) int {
		return cmp.Compare(left["name"].(string), right["name"].(string))
	})
	return map[string]any{"record_types": types}, nil
}

func describeFields(ctx context.Context, input json.RawMessage) (any, error) {
	wanted, err := read[typeInput](input)
	if err != nil {
		return nil, err
	}
	kind, err := openType(ctx, wanted.Type)
	if err != nil {
		return nil, err
	}
	described := make([]map[string]any, len(kind.fields.shown))
	for index := range kind.fields.shown {
		described[index] = kind.fields.shown[index].described()
	}
	return map[string]any{"record_type": kind.Type, "fields": described}, nil
}

func (t *toolbox) get(ctx context.Context, input json.RawMessage) (any, error) {
	wanted, err := read[recordInput](input)
	if err != nil {
		return nil, err
	}
	kind, err := openType(ctx, wanted.Type)
	if err != nil {
		return nil, err
	}
	id, values, err := kind.load(ctx, wanted.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "title": kind.titleOf(values), "values": kind.fields.readable(values, t.people, nil)}, nil
}

func (t *toolbox) conditions(kind *opened, wanted []conditionInput) (*query.Filter, error) {
	filters := make([]query.Filter, len(wanted))
	for index, condition := range wanted {
		known := kind.fields.find(condition.Field)
		if known == nil || !known.Filterable() {
			return nil, invalid("%s is not a field that can be filtered; call describe_fields", condition.Field)
		}
		operator := query.Operator(strings.ToLower(strings.TrimSpace(condition.Operator)))
		if !operator.Known() {
			return nil, invalid("unknown operator %s", condition.Operator)
		}
		value, err := t.compared(known, operator, condition.Value)
		if err != nil {
			return nil, invalid("%s: %s", known.Label, err)
		}
		filters[index] = *query.Where(known.Key, operator, value)
	}
	if len(filters) == 0 {
		return nil, nil
	}
	return query.And(filters...), nil
}

func (t *toolbox) compared(known *knownField, operator query.Operator, value any) (any, error) {
	single := *known
	if known.Type == field.MultiSelect {
		resolved, definition := *known.Resolved, *known.Definition
		definition.Type, resolved.Definition = field.Select, &definition
		single.Resolved = &resolved
	}
	convert := func(value any) (any, error) {
		switch single.Type {
		case field.Select, field.Checkbox, field.User, field.Date:
			return single.coerce(value, t.people)
		}
		return value, nil
	}
	operand := operator.Operand()
	items, many := value.([]any)
	switch {
	case operand == query.NoOperand:
		return nil, nil
	case operand == query.ListOf && !many:
		items, many = []any{value}, true
	}
	if !many || operand != query.ListOf && operand != query.PairOf {
		return convert(value)
	}
	converted := make([]any, len(items))
	for index, item := range items {
		found, err := convert(item)
		if err != nil {
			return nil, err
		}
		converted[index] = found
	}
	return converted, nil
}

func (t *toolbox) search(ctx context.Context, input json.RawMessage) (any, error) {
	wanted, err := read[searchInput](input)
	if err != nil {
		return nil, err
	}
	kind, err := openType(ctx, wanted.Type)
	if err != nil {
		return nil, err
	}
	filter, err := t.conditions(kind, wanted.Conditions)
	if err != nil {
		return nil, err
	}
	asked := &query.Query{Filter: filter, Limit: mostFound}
	if wanted.Limit != nil {
		asked.Limit = int(min(max(*wanted.Limit, 1), mostFound))
	}
	if wanted.Text != nil {
		asked.Search = strings.TrimSpace(*wanted.Text)
	}
	found, total, err := records.Rows(ctx, kind.Type, asked)
	if digits := digitsIn(asked.Search); err == nil && total == 0 && len(digits) >= fewestDigits && digits != asked.Search {
		asked.Search = digits
		found, total, err = records.Rows(ctx, kind.Type, asked)
	}
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if err := payload.Convert(found, &rows); err != nil {
		return nil, err
	}
	keys := []string{}
	for _, name := range wanted.Fields {
		if known := kind.fields.find(name); known != nil && len(keys) < mostShown {
			keys = append(keys, known.Key)
		}
	}
	shown := make([]map[string]any, len(rows))
	for index, values := range rows {
		shown[index] = map[string]any{"id": values["id"], "title": kind.titleOf(values), "values": kind.fields.readable(values, t.people, keys)}
	}
	return map[string]any{"total": total, "records": shown}, nil
}

func digitsIn(written string) string {
	return strings.Map(func(letter rune) rune {
		if letter >= '0' && letter <= '9' {
			return letter
		}
		return -1
	}, written)
}
