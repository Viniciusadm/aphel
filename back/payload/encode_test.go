package payload

import (
	"encoding/json"
	"testing"
)

func TestEncodeNeverAnswersNullForAnEmptyList(t *testing.T) {
	type inner struct {
		Names []string          `json:"names"`
		Known map[string]string `json:"known"`
	}
	type outer struct {
		Items   []inner         `json:"items"`
		One     inner           `json:"one"`
		Missing *inner          `json:"missing"`
		Raw     json.RawMessage `json:"raw"`
		Any     any             `json:"any"`
		Flags   map[string]any  `json:"flags"`
		Text    string          `json:"text"`
		Absent  []string        `json:"absent,omitempty"`
	}
	written, err := Encode(outer{Flags: map[string]any{"b": nil, "a": 1.0}, Text: "<&>\u2028"})
	expected := `{"items":[],"one":{"names":[],"known":{}},"missing":null,"raw":null,"any":null,"flags":{"a":1,"b":null},"text":"<&>\u2028"}`
	if err != nil || string(written) != expected {
		t.Errorf("wrote %s, %v", written, err)
	}
}
