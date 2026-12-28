package portable

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/fields/settings"
	"aphel/payload"
	"aphel/record"
)

const FieldsSection = "fields"

type Field struct {
	_          payload.Strict
	RecordType string   `json:"record_type"`
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Type       string   `json:"type"`
	Required   bool     `json:"required,default,omitempty"`
	Unique     bool     `json:"unique,default,omitempty"`
	Searchable bool     `json:"searchable,default,omitempty"`
	Config     any      `json:"config,default,omitempty"`
	Options    []Option `json:"options,default,omitempty"`
}

type Option struct {
	_     payload.Strict
	Value string  `json:"value"`
	Label string  `json:"label"`
	Color *string `json:"color,omitempty"`
}

func Fields(whole *configuration.Package) []Field {
	declared, _ := configuration.ParseSection[[]Field](whole.Section(FieldsSection))
	return declared
}

func (f *Field) Definition(id string, position int) (*field.Definition, []configuration.Issue) {
	var issues Issues
	refuse := func(path, code, problem string) {
		if problem != "" {
			issues.Add(path, code, problem)
		}
	}
	key := strings.TrimSpace(f.Key)
	if !configuration.ValidKey(key) {
		issues.Add("key", configuration.CodeInvalidKey, configuration.KeyShape)
	}
	label, problem := settings.Label(f.Label)
	refuse("label", "invalid_label", problem)
	config, problems := field.ParseConfig(f.Config)
	for _, found := range problems {
		issues.Add("config."+found.Field, "invalid_config", found.Message)
	}
	kind := f.declaredType(&config, problems, &issues)
	options := f.options(kind, &issues)
	if len(issues) > 0 {
		return nil, issues
	}
	return &field.Definition{
		ID: id, RecordType: f.RecordType, Key: key, Label: label, Type: kind, Required: f.Required, Unique: f.Unique,
		Searchable: f.Searchable, Active: true, Position: position, Config: config, Options: options,
	}, nil
}

func (f *Field) declaredType(config *field.Config, problems fault.Problems, issues *Issues) field.Type {
	declared := strings.TrimSpace(f.Type)
	switch {
	case declared == field.Formula && config.Result == "" && len(problems) == 0:
		issues.Add("config.expression", "invalid_config", "is required for formula fields")
	case declared == field.Formula:
		return config.Result
	case !field.Type(declared).Known():
		issues.Add("type", "invalid_field_type", "is not a known field type")
		return ""
	case config.Result != "":
		issues.Add("config.expression", "invalid_config", "is only accepted by formula fields")
	}
	return field.Type(declared)
}

func (f *Field) options(kind field.Type, issues *Issues) []field.Option {
	if kind.Known() && !kind.HasOptions() {
		if len(f.Options) > 0 {
			issues.Add("options", "options_not_supported", "are only accepted by select and multi_select fields")
		}
		return nil
	}
	if len(f.Options) > settings.MostOptions {
		issues.Add("options", "too_many_options", fmt.Sprintf("a field can have at most %d options", settings.MostOptions))
		return nil
	}
	seen := map[string]bool{}
	options := make([]field.Option, len(f.Options))
	for index, written := range f.Options {
		path := "options." + strconv.Itoa(index)
		value := strings.TrimSpace(written.Value)
		switch {
		case !configuration.ValidKey(value):
			issues.Add(path+".value", "invalid_option_value", configuration.KeyShape)
		case seen[value]:
			issues.Add(path+".value", "duplicated_option", "is duplicated")
		}
		seen[value] = true
		label, problem := settings.Label(written.Label)
		if problem != "" {
			issues.Add(path+".label", "invalid_label", problem)
		}
		color, problem := settings.Color(written.Color)
		if problem != "" {
			issues.Add(path+".color", "invalid_color", problem)
		}
		options[index] = field.Option{ID: clock.NewID(), Value: value, Label: label, Color: color, Position: index, Active: true}
	}
	return options
}

func FieldOf(known *field.Definition) Field {
	written := Field{
		RecordType: known.RecordType, Key: known.Key, Label: known.Label, Type: known.TypeName(),
		Required: known.Required, Unique: known.Unique, Searchable: known.Searchable,
	}
	if config := known.Config.JSON(); len(config) > 0 {
		written.Config = config
	}
	options := slices.Clone(known.Options)
	slices.SortStableFunc(options, func(left, right field.Option) int {
		return cmp.Or(cmp.Compare(left.Position, right.Position), strings.Compare(left.ID, right.ID))
	})
	for _, option := range options {
		if option.Active {
			written.Options = append(written.Options, Option{Value: option.Value, Label: option.Label, Color: option.Color})
		}
	}
	return written
}

func ProjectedFields(entity *record.Entity, stored []field.Definition, declared []Field) *fields.Set {
	definitions := slices.Clone(stored)
	position := 0
	for index := range definitions {
		position = max(position, definitions[index].Position)
	}
	for index := range declared {
		written := &declared[index]
		if written.RecordType != entity.Type {
			continue
		}
		position++
		projected, issues := written.Definition(clock.NewID(), position)
		if len(issues) > 0 {
			continue
		}
		place := slices.IndexFunc(definitions, func(known field.Definition) bool { return known.Key == projected.Key })
		if place < 0 {
			definitions = append(definitions, *projected)
			continue
		}
		reactivate(&definitions[place], projected)
	}
	return fields.SetOf(entity, definitions)
}

func reactivate(known, projected *field.Definition) {
	if known.System {
		return
	}
	known.Active, known.Required = true, projected.Required
	known.Options = slices.Clone(known.Options)
	for _, option := range projected.Options {
		if current := known.OptionWith(option.Value); current != nil {
			current.Active = true
			continue
		}
		known.Options = append(known.Options, option)
	}
}
