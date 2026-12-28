package manifest

import (
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/field"
	"aphel/objects"
)

const scopeShape = "must be own, team or organization"

func validScope(scope string) bool {
	_, known := access.ParseReach(scope)
	return known
}

func (i *inspection) entities() {
	for index := range i.Entities {
		entity := &i.Entities[index]
		path := fmt.Sprintf("entities[%d]", index)
		i.refuse(!isKey(entity.Key, longestKey) || len(i.ObjectKey(entity.Key)) > longestObject, path+".key", "must be a short lowercase key")
		i.refuse(entity.PermissionScope != nil && !validScope(*entity.PermissionScope), path+".permission_scope", scopeShape)
		i.refuse(!validPermissions(entity.Needs), path+".needs", "must list permission keys")
		i.refuse(entity.Follows != nil && !access.Permission(*entity.Follows+".read").Valid(), path+".follows", "must be a record type such as plugin.entity")
		for position := range entity.Fields {
			i.field(fmt.Sprintf("%s.fields[%d]", path, position), &entity.Fields[position])
		}
	}
}

func (i *inspection) extensions() {
	own := i.RecordTypes()
	for index := range i.Fields {
		added := &i.Fields[index]
		path := fmt.Sprintf("fields[%d]", index)
		i.refuse(i.custom(added.RecordType) && !slices.Contains(own, added.RecordType) && !slices.Contains(i.host.Extensible, added.RecordType), path+".record_type",
			"cannot extend custom objects or entities of other plugins unless they declare `extensible = true`")
		i.field(path, &added.Field)
	}
}

func (i *inspection) custom(recordType string) bool {
	owner, entity, split := strings.Cut(recordType, ".")
	return split && objects.ValidKey(entity) && (owner+"." == objects.Prefix || objects.ValidKey(owner) && !slices.Contains(i.host.Modules, owner))
}

func (f *Field) Config() (field.Config, []string, []string) {
	written := map[string]any{}
	put := func(key string, value any, present bool) {
		if present {
			written[key] = value
		}
	}
	text := func(key string, value *string) {
		if value != nil {
			written[key] = *value
		}
	}
	number := func(key string, value *uint32) {
		if value != nil {
			written[key] = int64(*value)
		}
	}
	put("min", f.Min, f.Min != nil)
	put("max", f.Max, f.Max != nil)
	put("default_value", f.Default, f.Default != nil)
	put("title_code", true, f.TitleCode)
	number("decimals", f.Decimals)
	number("max_length", f.MaxLength)
	text("pattern", f.Pattern)
	text("mask", f.Mask)
	text("currency", f.Currency)
	text("target_record_type", f.Target)
	config, problems := field.ParseConfig(written)
	if len(problems) == 0 {
		problems = config.Problems(field.Type(f.Type))
	}
	names, messages := make([]string, len(problems)), make([]string, len(problems))
	for index, problem := range problems {
		names[index], messages[index] = problem.Field, problem.Message
	}
	return config, names, messages
}

func (i *inspection) field(path string, declared *Field) {
	i.refuse(!isKey(declared.Key, longestName), path+".key", "must be a lowercase key")
	kind := field.Type(declared.Type)
	switch {
	case !kind.Known():
		i.check(path+".type", "is not a known field type")
		return
	case kind == field.Record && declared.Target == nil:
		i.check(path+".target", "is required for record fields")
	case kind.HasOptions() && len(declared.Options) == 0:
		i.check(path+".options", "is required for select fields")
	}
	_, names, messages := declared.Config()
	for index := range names {
		i.check(path+"."+names[index], messages[index])
	}
	i.refuse(declared.Unique && !kind.Unique(), path+".unique", "is only supported by text, number, url, email and phone fields")
}

func (i *inspection) managedRecords() {
	for index := range i.ManagedRecords {
		managed := &i.ManagedRecords[index]
		path := fmt.Sprintf("managed_records[%d]", index)
		i.refuse(strings.TrimSpace(managed.RecordType) == "", path+".record_type", "is required")
		if when := managed.WhenField; when != nil {
			i.refuse(!slices.ContainsFunc(i.Fields, func(added ExtensionField) bool { return added.RecordType == managed.RecordType && added.Key == *when }),
				path+".when_field", "must be a field this plugin adds to the record type in `fields`")
			i.refuse(managed.Create == Owner, path+".create", "cannot be reserved together with `when_field`")
		}
		for position, locked := range managed.Fields {
			i.refuse(locked != Everything && !isKey(locked, longestName), fmt.Sprintf("%s.fields[%d]", path, position), "must be `*` or a field key")
		}
		i.refuse(len(managed.Fields) == 0 && managed.Create == Anyone && managed.Delete == Anyone && managed.Archive == Anyone, path,
			"must lock fields or reserve create, delete or archive to the plugin")
		i.refuse(slices.ContainsFunc(i.ManagedRecords[:index], func(previous ManagedRecord) bool {
			return previous.RecordType == managed.RecordType && same(previous.WhenField, managed.WhenField)
		}), path+".record_type", "is declared twice with the same `when_field`")
	}
}

func same(left, right *string) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}
