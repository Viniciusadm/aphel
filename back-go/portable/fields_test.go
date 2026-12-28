package portable

import (
	"testing"

	"aphel/contracts/configuration"
	"aphel/field"
	"aphel/record"
)

func text(written string) *string { return &written }

func TestFieldDefinitions(t *testing.T) {
	cases := map[string]Field{
		"key":               {Key: "Bad Key", Label: "A", Type: "text"},
		"label":             {Key: "a", Label: " ", Type: "text"},
		"type":              {Key: "a", Label: "A", Type: "nope"},
		"config.expression": {Key: "a", Label: "A", Type: field.Formula},
		"options":           {Key: "a", Label: "A", Type: "number", Options: []Option{{Value: "x", Label: "X"}}},
		"options.0.color":   {Key: "a", Label: "A", Type: "select", Options: []Option{{Value: "x", Label: "X", Color: text("red")}}},
		"options.1.value":   {Key: "a", Label: "A", Type: "select", Options: []Option{{Value: "x", Label: "X"}, {Value: "x", Label: "Y"}}},
	}
	for path, written := range cases {
		if _, issues := written.Definition("1", 0); len(issues) != 1 || issues[0].Path != path {
			t.Errorf("%s: %v", path, issues)
		}
	}
	sound := Field{RecordType: "deal", Key: " kind ", Label: " Tipo ", Type: "select", Options: []Option{{Value: "x", Label: "X", Color: text("#ABCDEF")}}}
	found, issues := sound.Definition("1", 3)
	if len(issues) > 0 || found.Key != "kind" || found.Label != "Tipo" || *found.Options[0].Color != "#abcdef" || found.Position != 3 {
		t.Errorf("%+v %v", found, issues)
	}
	if back := FieldOf(found); back.Type != "select" || len(back.Options) != 1 || back.Config != nil {
		t.Errorf("%+v", back)
	}
}

func TestProjectedFields(t *testing.T) {
	entity := &record.Entity{Type: "deal"}
	stored := []field.Definition{{ID: "1", RecordType: "deal", Key: "kind", Type: field.Select, Options: []field.Option{{Value: "x"}}}}
	declared := []Field{
		{RecordType: "deal", Key: "kind", Label: "Kind", Type: "select", Options: []Option{{Value: "x", Label: "X"}, {Value: "y", Label: "Y"}}},
		{RecordType: "deal", Key: "size", Label: "Size", Type: "number"},
		{RecordType: "lead", Key: "other", Label: "Other", Type: "number"},
	}
	set := ProjectedFields(entity, stored, declared)
	kind := set.Active("kind")
	if len(set.Fields) != 2 || kind == nil || len(kind.Options) != 2 || !kind.Options[0].Active {
		t.Errorf("%+v", set.Fields)
	}
	if stored[0].Active || stored[0].Options[0].Active || len(stored[0].Options) != 1 {
		t.Error("the stored definitions were changed")
	}
}

func TestDefaultsOfObjects(t *testing.T) {
	whole := &configuration.Package{Sections: map[string]any{ObjectsSection: map[string]any{
		"objects":       []any{map[string]any{"key": "thing", "label_singular": "a", "label_plural": "b"}},
		"relationships": []any{map[string]any{"key": "k", "inverse_key": "i", "from_type": "a", "to_type": "b", "cardinality": "one_to_one", "from_label": "a", "to_label": "b"}},
	}}}
	declared := CustomObjects(whole)
	if len(declared.Objects) != 1 || declared.Objects[0].TitleKey != "name" || !declared.Objects[0].HasOwner() || declared.Relationships[0].OnDelete != "restrict" {
		t.Errorf("%+v", declared)
	}
}
