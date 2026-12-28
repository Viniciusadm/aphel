package payload

import (
	"reflect"
	"testing"
)

type shade struct {
	Name  string            `json:"name,default"`
	Notes map[string]string `json:"notes,default"`
	Tags  []string          `json:"tags,default"`
}

func (s *shade) Defaults() { s.Name = "gray" }

type wall struct {
	shadeBase
	Shade shade `json:"shade,default"`
}

type shadeBase struct {
	Kind string `json:"kind"`
}

func TestDefaultsAndEmbeddedFields(t *testing.T) {
	var found wall
	if err := Decode([]byte(`{"kind":"a"}`), &found); err != nil {
		t.Fatal(err)
	}
	expected := wall{shadeBase{"a"}, shade{"gray", map[string]string{}, []string{}}}
	if !reflect.DeepEqual(found, expected) {
		t.Errorf("%+v", found)
	}
	if err := Decode([]byte(`{"kind":"a","shade":{"name":"","tags":["x"]}}`), &found); err != nil || found.Shade.Name != "" || len(found.Shade.Tags) != 1 {
		t.Errorf("%+v, %v", found, err)
	}
	if err := Decode([]byte(`{}`), &found); err == nil {
		t.Error("the embedded field is required")
	}
}

func TestPairsAreReadFromLists(t *testing.T) {
	var read struct {
		Headers [][2]string `json:"headers"`
	}
	for body, valid := range map[string]bool{
		`{"headers":[["a","b"],["c","d"]]}`: true, `{"headers":[]}`: true,
		`{"headers":[["a"]]}`: false, `{"headers":[["a","b","c"]]}`: false, `{"headers":[1]}`: false, `{"headers":[["a",1]]}`: false,
	} {
		if err := Decode([]byte(body), &read); (err == nil) != valid {
			t.Errorf("%s: got %v and error %v", body, read.Headers, err)
		}
	}
}
