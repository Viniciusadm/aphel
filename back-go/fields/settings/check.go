package settings

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/record"
)

const (
	longestLabel = 140
	longestKey   = 64
	MostCustom   = 200
	MostOptions  = 500

	BadKey = "must be snake_case: lowercase letters, digits and single underscores, starting with a letter (max 64)"

	codeKeyTaken     = "field_key_taken"
	codeOptionTaken  = "option_value_taken"
	codeLocked       = "system_field_locked"
	codeIncompatible = "incompatible_field_type"
)

type FormulaCheck func(ctx context.Context, registry *record.Registry, known *field.Definition) (fault.Problems, error)

func Label(text string) (label, problem string) {
	label = strings.TrimSpace(text)
	if label == "" || utf8.RuneCountInString(label) > longestLabel {
		return "", fmt.Sprintf("must have between 1 and %d characters", longestLabel)
	}
	return label, ""
}

func parseConfig(value any, problems *fault.Problems) (field.Config, bool) {
	config, found := field.ParseConfig(value)
	for _, problem := range found {
		problems.Check("config."+problem.Field, problem.Message)
	}
	return config, len(found) == 0
}

func declaredType(name string, config *field.Config, sound bool, problems *fault.Problems) (field.Type, bool) {
	if name == field.Formula {
		if sound && config.Result == "" {
			problems.Check("config.expression", "is required for formula fields")
		}
		return config.Result, config.Result != ""
	}
	kind := field.Type(name)
	switch {
	case !kind.Known():
		problems.Check("field_type", "is not a known field type")
	case config.Result != "":
		problems.Check("config.expression", "is only accepted by formula fields")
	case kind == field.References || kind.HoldsFiles():
		problems.Check("field_type", "is only available to fields declared by modules and plugins")
	}
	return kind, kind.Known()
}

func Problems(registry *record.Registry, known *field.Definition) (problems fault.Problems) {
	for _, problem := range known.Config.Problems(known.Type) {
		problems.Check("config."+problem.Field, problem.Message)
	}
	if target := known.Config.Target; target != "" && registry.Find(target) == nil {
		problems.Check("config.target_record_type", "is not a registered record type")
	}
	if known.IsFormula() && known.Required {
		problems.Check("is_required", "is not supported by formula fields")
	}
	if known.IsFormula() && known.Unique {
		problems.Check("is_unique", "is not supported by formula fields")
	}
	if known.Unique && !known.Type.Unique() {
		problems.Check("is_unique", fmt.Sprintf("is not supported by %s fields", known.Type))
	}
	if known.Searchable && !known.Type.Textual() {
		problems.Check("is_searchable", fmt.Sprintf("is not supported by %s fields", known.Type))
	}
	if known.Config.Default != nil && len(problems) == 0 {
		if _, err := known.Parse(known.Config.Default); err != nil {
			problems.Check("config.default_value", err.Error())
		}
	}
	return problems
}

func formulaProblems(ctx context.Context, registry *record.Registry, known *field.Definition) (problems fault.Problems, err error) {
	checks, err := module.Extensions[FormulaCheck](ctx)
	if err != nil {
		return nil, err
	}
	if len(checks) == 0 {
		return nil, fault.New(fault.Internal, "", "computed field validation is unavailable")
	}
	for _, check := range checks {
		found, err := check(ctx, registry, known)
		if err != nil {
			return nil, err
		}
		problems = append(problems, found...)
	}
	return problems, nil
}
