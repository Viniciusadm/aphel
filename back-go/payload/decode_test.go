package payload

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"reflect"
	"testing"

	"aphel/fault"
)

type Shade string

func (Shade) Choices() []string { return []string{"dark", "light"} }

type Item struct {
	_      Strict
	Label  string `json:"label"`
	Amount *int64 `json:"amount"`
}

type StrictBody struct {
	_      Strict
	Name   string           `json:"name"`
	Color  *string          `json:"color"`
	Public bool             `json:"public,default"`
	Kinds  []string         `json:"kinds,default"`
	Items  []Item           `json:"items,default"`
	Parent Optional[string] `json:"parent"`
	Count  *uint32          `json:"count"`
	Ratio  *float64         `json:"ratio"`
	Shade  *Shade           `json:"shade"`
	Extra  *any             `json:"extra"`
}

type LooseBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type TwoBody struct {
	_     Strict
	Left  *bool `json:"left"`
	Right *bool `json:"right"`
}

type OneBody struct {
	_    Strict
	Only *bool `json:"only"`
}

func TestDecodeAnswersLikeRust(t *testing.T) {
	content, err := os.ReadFile("testdata/rust.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Shape  string
		Body   string
		Result map[string]any
	}
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	for _, example := range cases {
		t.Run(example.Shape+" "+example.Body, func(t *testing.T) {
			target := map[string]any{"strict": &StrictBody{}, "loose": &LooseBody{}, "two": &TwoBody{}, "one": &OneBody{}}[example.Shape]
			answer := outcome(t, Decode([]byte(example.Body), target), target)
			if !reflect.DeepEqual(answer, example.Result) {
				t.Errorf("got  %v\nwant %v", answer, example.Result)
			}
		})
	}
}

func outcome(t *testing.T, failure error, target any) map[string]any {
	t.Helper()
	var known *fault.Error
	if errors.As(failure, &known) {
		if len(known.Fields) == 0 {
			return map[string]any{"message": known.Message}
		}
		return map[string]any{"field": known.Fields[0].Field, "message": known.Fields[0].Message}
	}
	written, err := json.Marshal(target)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(written, &value); err != nil {
		t.Fatal(err)
	}
	maps.DeleteFunc(value, func(name string, _ any) bool { return name == "parent" })
	if body, ok := target.(*StrictBody); ok && body.Parent.Set {
		value["parent"] = nil
		if body.Parent.Value != nil {
			value["parent"] = *body.Parent.Value
		}
	}
	return map[string]any{"value": value}
}

type choiceBody struct {
	Action namedChoice `json:"action"`
}

type namedChoice struct{}

func (namedChoice) Accept(any) error { return &Misplaced{Key: "kind", Problem: "unknown variant"} }

func TestMisplacedProblemNamesTheKeyInside(t *testing.T) {
	refused := outcome(t, Decode([]byte(`{"action":{"kind":"zz"}}`), &choiceBody{}), nil)
	if refused["field"] != "action.kind" {
		t.Errorf("the problem was placed at %v", refused)
	}
}

func TestDecodeTextKeepsThePositionAndDecodeValuesDropsIt(t *testing.T) {
	var kept, dropped StrictBody
	written := []byte(`{"name": 3}`)
	withPosition, without := DecodeText(written, &kept, "metadata"), DecodeValues(written, &dropped, "metadata")
	if withPosition == nil || without == nil {
		t.Fatalf("accepted: %v, %v", withPosition, without)
	}
	if !position.MatchString(withPosition.Error()) || position.ReplaceAllString(withPosition.Error(), "") != without.Error() {
		t.Fatalf("%q and %q", withPosition, without)
	}
}
