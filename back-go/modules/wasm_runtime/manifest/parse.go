package manifest

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"aphel/fault"
	"aphel/payload"

	"github.com/pelletier/go-toml/v2"
)

var removed = map[string]string{
	"conflicts_with": "provide the contract of the module you replace through provides.contracts",
}

func Parse(text string) (*Manifest, error) {
	table, err := Table(text)
	if err != nil {
		return nil, Invalid(err.Error())
	}
	for field, hint := range sorted(removed) {
		if _, present := table[field]; present {
			return nil, Invalid(fmt.Sprintf("`%s` was removed; %s", field, hint))
		}
	}
	return convert(table)
}

func Table(text string) (map[string]any, error) {
	var table map[string]any
	if err := toml.Unmarshal([]byte(text), &table); err != nil {
		return nil, err
	}
	plain(table)
	return table, nil
}

func Decode(written []byte) (*Manifest, error) { return convert(json.RawMessage(written)) }

func convert(written any) (*Manifest, error) {
	found := &Manifest{}
	if err := payload.Convert(written, found); err != nil {
		return nil, Invalid(err.Error())
	}
	return found, nil
}

func Invalid(reason string) error {
	return fault.New(fault.Validation, CodeInvalid, "plugin.toml is invalid: "+reason)
}

func plain(value any) any {
	switch known := value.(type) {
	case map[string]any:
		for key, inner := range known {
			known[key] = plain(inner)
		}
	case []any:
		for index, inner := range known {
			known[index] = plain(inner)
		}
	case float64:
		if known == math.Trunc(known) && math.Abs(known) < 1e15 {
			return json.Number(strconv.FormatFloat(known, 'f', 1, 64))
		}
	}
	return value
}
