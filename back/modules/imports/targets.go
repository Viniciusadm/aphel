package imports

import (
	"context"
	"slices"

	"aphel/contracts/imports"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/objects"
	"aphel/record"
)

const relationPrefix = "relations."

type target struct {
	imports.Target
	aliases []string
}

func (t *target) relation() bool { return t.RelationTarget != nil }

func creatable(registry *record.Registry, kind string) (bool, error) {
	entity := registry.Find(kind)
	if entity == nil {
		return false, nil
	}
	policy, err := imports.PolicyOf(entity)
	return policy.LabelCreation, err
}

func targetsOf(ctx context.Context, set *fields.Set) ([]target, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	policy, err := imports.PolicyOf(set.Entity)
	if err != nil {
		return nil, err
	}
	found := []target{}
	for index := range set.Fields {
		known := &set.Fields[index]
		key := known.Definition.Key
		if !known.Usable() || known.Access != fields.Editable || known.Definition.IsFormula() || slices.Contains(policy.Excluded, key) {
			continue
		}
		added := target{imports.Target{
			Key: key, Label: known.Definition.Label, FieldType: string(known.Definition.Type), Required: known.Definition.Required, Custom: known.Custom(),
		}, policy.Aliases[key]}
		if by, satisfied := policy.SatisfiedBy[key]; satisfied {
			added.SatisfiedBy = &by
		}
		if added.CanCreate, err = creatable(registry, known.Definition.Config.Target); err != nil {
			return nil, err
		}
		found = append(found, added)
	}
	return linkedTargets(ctx, registry, set.Entity, &policy, found)
}

func linkedTargets(ctx context.Context, registry *record.Registry, entity *record.Entity, policy *imports.Policy, found []target) ([]target, error) {
	if !slices.ContainsFunc(entity.Relations, func(relation record.Relation) bool { return relation.Link() != nil }) {
		return found, nil
	}
	schema, err := objects.SchemaOf(ctx)
	if err != nil {
		return nil, err
	}
	for index := range entity.Relations {
		relation := &entity.Relations[index]
		path := relation.Link()
		if path == nil {
			continue
		}
		required := path.Inverse && slices.ContainsFunc(schema.Relationships, func(known objects.Relationship) bool {
			return known.ID == path.Relationship && known.Required
		})
		key := relationPrefix + relation.Key
		added := target{imports.Target{
			Key: key, Label: relation.Labels.Text(), FieldType: string(field.Record), Required: required, RelationTarget: &relation.Target, Multiple: !path.Single,
		}, policy.Aliases[key]}
		if added.CanCreate, err = creatable(registry, relation.Target); err != nil {
			return nil, err
		}
		found = append(found, added)
	}
	return found, nil
}

func editable(known *fields.Resolved) bool {
	return known.Access == fields.Editable && !known.Definition.IsFormula() && (known.System == nil || known.System.Writable())
}

func find(targets []target, key string) *target {
	if position := slices.IndexFunc(targets, func(known target) bool { return known.Key == key }); position >= 0 {
		return &targets[position]
	}
	return nil
}

func suggest(headers []string, targets []target) []*string {
	suggested, used := make([]*string, len(headers)), map[string]bool{}
	for _, matches := range []func(*target, string) bool{
		func(known *target, header string) bool { return imports.NormalizeLabel(known.Label) == header },
		func(known *target, header string) bool { return imports.NormalizeLabel(known.Key) == header },
		func(known *target, header string) bool {
			return slices.ContainsFunc(known.aliases, func(alias string) bool { return imports.NormalizeLabel(alias) == header })
		},
	} {
		for index := range headers {
			header := imports.NormalizeLabel(headers[index])
			if suggested[index] != nil || header == "" {
				continue
			}
			for place := range targets {
				if known := &targets[place]; !used[known.Key] && matches(known, header) {
					suggested[index], used[known.Key] = &known.Key, true
					break
				}
			}
		}
	}
	return suggested
}

func columnsOf(key imports.DuplicateKey, entity *record.Entity) []string {
	var found []string
	for index := range entity.Fields {
		known := &entity.Fields[index]
		if known.Computed != "" || known.Contributed() {
			continue
		}
		matches := false
		switch key {
		case imports.ByEmail:
			matches = known.Type == field.Email
		case imports.ByPhone:
			matches = known.Type == field.Phone
		case imports.ByDocument:
			matches = documentMask(known) != ""
		case imports.ByName:
			matches = known.Key == entity.Title
		case imports.ByDomain:
			matches = slices.ContainsFunc(entity.Aliases, func(alias record.Alias) bool {
				return alias.As == record.Domain && alias.Column == known.StoredIn()
			})
		}
		if matches {
			found = append(found, known.Key)
		}
	}
	return found
}

func documentMask(known *record.Field) field.Mask {
	switch mask := known.Config.Mask; mask {
	case "cpf", "cnpj", "cpf_cnpj":
		return mask
	}
	return ""
}

func supports(key imports.DuplicateKey, entity *record.Entity) bool {
	return key == imports.NoKey || len(columnsOf(key, entity)) > 0
}

func keysOf(entity *record.Entity) []imports.DuplicateKey {
	var known []imports.DuplicateKey
	for _, key := range []imports.DuplicateKey{imports.ByDomain, imports.ByEmail, imports.ByPhone, imports.ByName, imports.ByDocument, imports.NoKey} {
		if supports(key, entity) {
			known = append(known, key)
		}
	}
	return known
}

func defaultOptions(entity *record.Entity) imports.Options {
	options := imports.Options{DuplicateKey: imports.NoKey, DuplicateStrategy: imports.Skip, CreateMissing: true}
	for _, key := range []imports.DuplicateKey{imports.ByEmail, imports.ByDomain} {
		if supports(key, entity) {
			options.DuplicateKey = key
		}
	}
	return options
}
