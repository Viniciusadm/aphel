package record

import (
	"fmt"
	"regexp"

	"aphel/fault"
	"aphel/field"
)

const longestColumn = 64

var (
	sqlName   = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
	typeShape = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)*$`)
)

func ValidColumn(name string) bool { return len(name) <= longestColumn && sqlName.MatchString(name) }

func ValidType(name string) bool { return len(name) <= longestColumn && typeShape.MatchString(name) }

func CheckType(name string) error {
	if ValidType(name) {
		return nil
	}
	return fault.Newf(fault.Validation, "", "record type must be lowercase letters, digits, dots or underscores and start with a letter (max %d)", longestColumn)
}

func (e *Entity) check() error {
	wrong := func(what, value string) error {
		return fmt.Errorf("record type %s: invalid %s %q", e.Type, what, value)
	}
	if !ValidType(e.Type) || !ValidType(e.Name()) {
		return wrong("entity key", e.Name())
	}
	for _, column := range e.columns() {
		if column != "" && !ValidColumn(column) {
			return wrong("column", column)
		}
	}
	names := map[string]bool{}
	for index := range e.Fields {
		known := &e.Fields[index]
		if names[known.Key] {
			return wrong("duplicated system field", known.Key)
		}
		names[known.Key] = true
		if problem := e.fieldProblem(known); problem != "" {
			return wrong(problem, known.Key)
		}
	}
	for index := range e.Relations {
		relation := &e.Relations[index]
		if names[relation.Key] || len(relation.Paths) == 0 || !ValidColumn(relation.Key) {
			return wrong("duplicated relation", relation.Key)
		}
		names[relation.Key] = true
	}
	return e.checkReferences(wrong)
}

func (e *Entity) columns() []string {
	columns := []string{e.Table, e.OwnerColumn, e.TeamColumn, e.DeletedColumn, e.ArchivedColumn}
	if e.Partition != nil {
		columns = append(columns, e.Partition.Column)
	}
	if e.Members != nil {
		columns = append(columns, e.Members.Table, e.Members.RecordColumn, e.Members.UserColumn, e.Members.RecordKey)
	}
	if e.Hierarchy != nil {
		columns = append(columns, e.Hierarchy.ParentColumn)
	}
	for _, known := range e.Fields {
		columns = append(columns, known.StoredIn())
	}
	for _, relation := range e.Relations {
		for _, path := range relation.Paths {
			columns = append(columns, path.Table, path.TypeColumn, path.IDColumn, path.TargetType, path.TargetID)
		}
	}
	for _, items := range e.Items {
		columns = append(columns, items.Key, items.Table, items.ParentColumn)
		for _, column := range items.Columns {
			columns = append(columns, column.Column)
		}
	}
	return columns
}

func (e *Entity) fieldProblem(known *Field) string {
	switch {
	case !field.Identifier(known.Key, longestColumn):
		return "system field key"
	case known.Type.Among(field.MultiSelect, field.References, field.File, field.Image, field.Document) && e.Storage != Managed:
		return "multi_select system field"
	case known.Computed != "" && (known.Searchable || known.Required):
		return "computed system field"
	case len(known.Config.Problems(known.Type)) > 0:
		return "system field config"
	case known.Extension == nil:
		return ""
	case known.Required || known.StoredIn() == known.Extension.RecordColumn || !ValidColumn(known.Extension.Table) || !ValidColumn(known.Extension.RecordColumn):
		return "extension column"
	}
	shadowed := find(e.Fields, func(other *Field) bool { return other.Extension == nil && other.StoredIn() == known.StoredIn() })
	if shadowed != nil {
		return "shadowed extension column"
	}
	return ""
}

func (e *Entity) checkReferences(wrong func(what, value string) error) error {
	fields := map[string]bool{}
	for _, reference := range e.References {
		known := e.Field(reference.Field)
		if fields[reference.Field] || known == nil && e.Storage != Dynamic {
			return wrong("reference field", reference.Field)
		}
		fields[reference.Field] = true
		if reference.OnDelete == Clear && known != nil && (known.Required || known.ReadOnly) {
			return wrong("reference clear policy", reference.Field)
		}
		if reference.Trait != "" && e.Field(reference.TypeField) == nil && e.Storage != Dynamic {
			return wrong("reference trait target", reference.Trait)
		}
	}
	return nil
}
