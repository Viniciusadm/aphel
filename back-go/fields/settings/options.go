package settings

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/payload"
	"aphel/text"
)

const invalidOption = "invalid option"

type OptionRequest struct {
	Value *string `json:"value"`
	Label string  `json:"label"`
	Color *string `json:"color"`
}

type UpdateOptionRequest struct {
	Label  *string                  `json:"label"`
	Color  payload.Optional[string] `json:"color"`
	Active *bool                    `json:"is_active"`
}

type optionSnapshot struct {
	Label  string  `json:"label"`
	Color  *string `json:"color"`
	Active bool    `json:"is_active"`
}

func Color(written *string) (color *string, problem string) {
	if written == nil {
		return nil, ""
	}
	tidy := strings.ToLower(strings.TrimSpace(*written))
	if len(tidy) != 7 || tidy[0] != '#' || strings.Trim(tidy[1:], "0123456789abcdef") != "" {
		return nil, "must be a hex color such as #1f6feb"
	}
	return &tidy, ""
}

func OptionValue(label string) string {
	var value strings.Builder
	pending := false
	for _, letter := range text.Plain(strings.TrimSpace(label)) {
		if (letter < 'a' || letter > 'z') && (letter < '0' || letter > '9') {
			pending = value.Len() > 0
			continue
		}
		if pending {
			value.WriteByte('_')
			pending = false
		}
		value.WriteRune(letter)
	}
	named := value.String()
	if named != "" && named[0] >= '0' && named[0] <= '9' {
		named = "option_" + named
	}
	return strings.TrimRight(named[:min(len(named), longestKey)], "_")
}

func buildOption(request OptionRequest, taken []field.Option, position int, path string, problems *fault.Problems) (field.Option, bool) {
	before := len(*problems)
	label, problem := Label(request.Label)
	problems.Check(path+"label", problem)
	value := ""
	if request.Value != nil {
		value = strings.TrimSpace(*request.Value)
	}
	if value == "" {
		value = freeValue(request.Label, taken)
	}
	if !field.Identifier(value, longestKey) {
		problems.Check(path+"value", badKey)
	}
	color, problem := Color(request.Color)
	problems.Check(path+"color", problem)
	return field.Option{ID: clock.NewID(), Value: value, Label: label, Color: color, Position: position, Active: true}, len(*problems) == before
}

func holds(options []field.Option, value string) bool {
	return slices.ContainsFunc(options, func(option field.Option) bool { return option.Value == value })
}

func freeValue(label string, taken []field.Option) string {
	base := OptionValue(label)
	if base == "" {
		base = "option"
	}
	candidate := base
	for suffix := 2; holds(taken, candidate); suffix++ {
		candidate = fmt.Sprintf("%s_%d", base, suffix)
	}
	return candidate
}

func buildOptions(kind field.Type, requests []OptionRequest, problems *fault.Problems) []field.Option {
	if !kind.HasOptions() {
		if len(requests) > 0 {
			problems.Check("options", "are only accepted by select and multi_select fields")
		}
		return nil
	}
	if len(requests) > mostOptions {
		problems.Check("options", fmt.Sprintf("a field can have at most %d options", mostOptions))
		return nil
	}
	var options []field.Option
	for index, request := range requests {
		path := fmt.Sprintf("options.%d.", index)
		option, sound := buildOption(request, options, index, path, problems)
		switch {
		case !sound:
		case holds(options, option.Value):
			problems.Check(path+"value", "is duplicated")
		default:
			options = append(options, option)
		}
	}
	return options
}

func manageOptions(ctx context.Context, kind, id string) (*managed, *fields.Resolved, error) {
	m, err := manage(ctx, kind)
	if err != nil {
		return nil, nil, err
	}
	known, err := m.editable(id)
	switch {
	case err != nil:
		return nil, nil, err
	case known.System != nil:
		return nil, nil, locked()
	case !known.Type.HasOptions():
		return nil, nil, fault.New(fault.Validation, "field_without_options", "only select and multi_select fields have options")
	}
	return m, known, nil
}

func optionChanges(before any, after *field.Option) ([]change.Field, error) {
	changes, err := change.Between(before, optionSnapshot{after.Label, after.Color, after.Active})
	for index := range changes {
		changes[index].Field = "options." + after.Value + "." + changes[index].Field
	}
	return changes, err
}

func (m *managed) applyOption(ctx context.Context, verb string, known *fields.Resolved, option *field.Option, changes []change.Field,
	write func(context.Context, *database.Tx) error) (*View, error) {
	details := map[string]any{"option_id": option.ID, "value": option.Value}
	return m.apply(ctx, operation{verb, known.Definition, details, changes, write})
}

func addOption(ctx context.Context, kind, id string, request OptionRequest) (*View, error) {
	m, known, err := manageOptions(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	if len(known.Options) >= mostOptions {
		return nil, fault.Field(invalidOption, "value", fmt.Sprintf("a field can have at most %d options", mostOptions))
	}
	next := 0
	for _, option := range known.Options {
		next = max(next, option.Position+1)
	}
	var problems fault.Problems
	option, _ := buildOption(request, known.Options, next, "", &problems)
	if err := problems.Failure(invalidOption); err != nil {
		return nil, err
	}
	if holds(known.Options, option.Value) {
		return nil, fault.Newf(fault.Conflict, codeOptionTaken, "the option %s already exists", option.Value)
	}
	changes, err := optionChanges(nil, &option)
	if err != nil {
		return nil, err
	}
	return m.applyOption(ctx, "option_created", known, &option, changes, func(ctx context.Context, tx *database.Tx) error {
		if err := insertOptions(ctx, tx, known.ID, []field.Option{option}); err != nil {
			return err
		}
		return touch(ctx, tx, known.ID)
	})
}

func changeOption(ctx context.Context, kind, id, optionID string, expected *time.Time, request UpdateOptionRequest) (*View, error) {
	m, known, err := manageOptions(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, known.UpdatedAt); err != nil {
		return nil, err
	}
	parsed, _ := clock.ParseID(optionID)
	current := known.OptionByID(parsed)
	if current == nil {
		return nil, fault.New(fault.NotFound, "field_option_not_found", "option was not found")
	}
	updated := *current
	var problems fault.Problems
	if request.Label != nil {
		label, problem := Label(*request.Label)
		problems.Check("label", problem)
		updated.Label = label
	}
	if request.Color.Set {
		color, problem := Color(request.Color.Value)
		problems.Check("color", problem)
		updated.Color = color
	}
	if request.Active != nil {
		updated.Active = *request.Active
	}
	if err := problems.Failure(invalidOption); err != nil {
		return nil, err
	}
	changes, err := optionChanges(optionSnapshot{current.Label, current.Color, current.Active}, &updated)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return m.unchanged(known), nil
	}
	return m.applyOption(ctx, "option_updated", known, &updated, changes,
		func(ctx context.Context, tx *database.Tx) error { return updateOption(ctx, tx, known.ID, &updated) })
}

func arrangeOptions(ctx context.Context, kind, id string, request OrderRequest) (*View, error) {
	m, known, err := manageOptions(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	var ids, values []string
	for _, option := range sortedOptions(known.Options) {
		ids, values = append(ids, option.ID), append(values, option.Value)
	}
	ordered, err := arranged(request.IDs, ids)
	if err != nil {
		return nil, err
	}
	if slices.Equal(ordered, ids) {
		return m.unchanged(known), nil
	}
	moved := make([]string, len(ordered))
	for index, optionID := range ordered {
		moved[index] = known.OptionByID(optionID).Value
	}
	return m.apply(ctx, operation{"options_reordered", known.Definition, map[string]any{"values": moved},
		[]change.Field{{Field: "options", Old: values, New: moved}}, func(ctx context.Context, tx *database.Tx) error {
			if err := reorder(ctx, tx, "field_options", "field_id", known.ID, ordered); err != nil {
				return err
			}
			return touch(ctx, tx, known.ID)
		}})
}
