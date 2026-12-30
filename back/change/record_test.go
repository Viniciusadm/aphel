package change

import (
	"reflect"
	"testing"
)

func TestBetween(t *testing.T) {
	type tag struct {
		Name  string   `json:"name"`
		Kinds []string `json:"kinds"`
	}
	changes, err := Between(tag{"a", []string{"x"}}, tag{"b", []string{"x"}})
	if err != nil || !reflect.DeepEqual(changes, []Field{{"name", "a", "b"}}) {
		t.Errorf("got %v, %v", changes, err)
	}
	changes, err = Between(nil, tag{"b", []string{}})
	if err != nil || !reflect.DeepEqual(changes, []Field{{"kinds", nil, []any{}}, {"name", nil, "b"}}) {
		t.Errorf("got %v, %v", changes, err)
	}
}

func TestChosenAuthor(t *testing.T) {
	id := "a"
	ctx := By(t.Context(), Actor{"plugin", &id})
	if known := From(ctx).Author; known == nil || known.Kind != "plugin" || *known.ID != id {
		t.Error(known)
	}
	if From(t.Context()).Author != nil {
		t.Error("leaked an author")
	}
}
