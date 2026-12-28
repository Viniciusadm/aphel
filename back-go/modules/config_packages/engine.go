package config_packages

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"

	"aphel/access"
	"aphel/contracts/configuration"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
)

type engine struct {
	known       []configuration.Section
	available   map[string]bool
	unavailable configuration.UnavailableFields
}

func sorted[V any](named map[string]V) []string { return slices.Sorted(maps.Keys(named)) }

func invalid(message string) error { return fault.New(fault.Validation, "", message) }

func sameText(left, right *string) bool {
	return left == right || left != nil && right != nil && *left == *right
}

func administer(ctx context.Context) error { return access.Require(ctx, access.SettingsManage) }

func newEngine(ctx context.Context) (*engine, error) {
	all, err := module.AllExtensions[configuration.Section](ctx)
	if err != nil {
		return nil, err
	}
	enabled, err := module.Extensions[configuration.Section](ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	e := &engine{known: append([]configuration.Section{rolesSection, teamsSection, fieldsSection}, all...), available: map[string]bool{}, unavailable: configuration.UnavailableFields{}}
	slices.SortStableFunc(e.known, func(left, right configuration.Section) int { return cmp.Compare(left.Order(), right.Order()) })
	for _, section := range append([]configuration.Section{rolesSection, teamsSection, fieldsSection}, enabled...) {
		e.available[section.Key()] = true
	}
	for _, entity := range registry.All() {
		for index := range entity.Fields {
			if entity.Fields[index].Unavailable {
				e.unavailable[configuration.FieldReference(entity.Type, entity.Fields[index].Key)] = true
			}
		}
	}
	return e, nil
}

func (e *engine) everything() *engine {
	complete := &engine{known: e.known, available: map[string]bool{}}
	for _, section := range e.known {
		complete.available[section.Key()] = true
	}
	return complete
}

func (e *engine) keys() []string {
	keys := make([]string, len(e.known))
	for index, section := range e.known {
		keys[index] = section.Key()
	}
	return keys
}

func (e *engine) each(whole *configuration.Package, visit func(configuration.Section, any) error) error {
	for _, section := range e.known {
		content, present := whole.Sections[section.Key()]
		if !present || !e.available[section.Key()] {
			continue
		}
		if err := visit(section, content); err != nil {
			return err
		}
	}
	return nil
}

func (e *engine) sections(whole *configuration.Package, available bool) []string {
	keys := []string{}
	for _, section := range e.known {
		if _, present := whole.Sections[section.Key()]; present && e.available[section.Key()] == available {
			keys = append(keys, section.Key())
		}
	}
	return keys
}

func (e *engine) prune(ctx context.Context, whole *configuration.Package) ([]string, error) {
	removed := map[string]bool{}
	err := e.each(whole, func(section configuration.Section, content any) error {
		pruning, prunes := section.(configuration.Pruning)
		if !prunes || len(e.unavailable) == 0 {
			return nil
		}
		kept, dropped, err := pruning.Prune(ctx, content, e.unavailable)
		if err != nil {
			return err
		}
		whole.Sections[section.Key()] = kept
		for _, name := range dropped {
			removed[name] = true
		}
		return nil
	})
	return append([]string{}, sorted(removed)...), err
}

func (e *engine) inspect(ctx context.Context, whole *configuration.Package, identified bool) ([]configuration.Issue, error) {
	issues := whole.HeaderIssues()
	if identified {
		issues = append(issues, whole.IdentityIssues()...)
	}
	known := e.keys()
	for _, key := range sorted(whole.Sections) {
		if !slices.Contains(known, key) {
			issues = append(issues, configuration.Issue{Path: "sections." + key, Code: "unknown_section", Message: "is not a section known by this Aphel"})
		}
	}
	err := e.each(whole, func(section configuration.Section, content any) error {
		found, err := section.Validate(ctx, whole, content)
		issues = append(issues, configuration.Under("sections."+section.Key(), found)...)
		return err
	})
	return issues, err
}

func (e *engine) plan(ctx context.Context, whole *configuration.Package) ([]configuration.Item, error) {
	items := []configuration.Item{}
	err := e.each(whole, func(section configuration.Section, content any) error {
		planned, err := section.Plan(ctx, whole, content)
		items = append(items, planned...)
		return err
	})
	return items, err
}

func (e *engine) export(ctx context.Context, wanted map[string]bool) (map[string]any, error) {
	exported := map[string]any{}
	for _, section := range e.known {
		if !wanted[section.Key()] {
			continue
		}
		content, err := section.Export(ctx)
		if err != nil {
			return nil, err
		}
		if content == nil {
			continue
		}
		var plain any
		if err := payload.Convert(content, &plain); err != nil {
			return nil, err
		}
		exported[section.Key()] = plain
	}
	return exported, nil
}

func refusedPackage(issues []configuration.Issue) error {
	refused := fault.Fields("the package is not valid")
	refused.Code = configuration.CodeInvalidPackage
	for _, issue := range issues {
		refused.Fields = append(refused.Fields, fault.Violation{Field: issue.Path, Message: issue.Message})
	}
	return refused
}

func refusedChoices(code, message string, problems map[string]string) error {
	if len(problems) == 0 {
		return nil
	}
	refused := fault.Fields(message)
	refused.Code = code
	for _, path := range sorted(problems) {
		refused.Fields = append(refused.Fields, fault.Violation{Field: path, Message: problems[path]})
	}
	return refused
}

func outdated(message string) error { return fault.New(fault.Conflict, "plan_outdated", message) }

func digest(value any) (string, error) {
	written, err := payload.Encode(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(written)
	return hex.EncodeToString(sum[:]), nil
}
