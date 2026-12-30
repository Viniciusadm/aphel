package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

type Difference struct {
	Path  string
	Left  string
	Right string
}

func (d Difference) String() string {
	return fmt.Sprintf("%s: %s | %s", d.Path, clip(d.Left), clip(d.Right))
}

func clip(text string) string {
	if characters := []rune(text); len(characters) > 200 {
		return string(characters[:200]) + "…"
	}
	return text
}

const measuredTime = "duration_ms"

func compareBodies(m *Matcher, left, right []byte) []Difference {
	before, beforeErr := decode(left)
	after, afterErr := decode(right)
	if beforeErr != nil || afterErr != nil {
		if m.Text(string(left), string(right)) || samePicture(left, right) {
			return nil
		}
		return []Difference{m.firstDifference("body", string(left), string(right))}
	}
	return compareValues(m, "body", before, after)
}

func decode(raw []byte) (any, error) {
	if bytes.HasPrefix(raw, []byte("PK\x03\x04")) {
		return unpacked(raw)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	err := decoder.Decode(&value)
	return value, err
}

func compareValues(m *Matcher, path string, left, right any) []Difference {
	if left == nil && strings.HasSuffix(path, ".ip") || strings.HasSuffix(path, "."+measuredTime) {
		return nil
	}
	switch before := left.(type) {
	case map[string]any:
		if after, ok := right.(map[string]any); ok {
			return compareObjects(m, path, before, after)
		}
	case []any:
		if after, ok := right.([]any); ok {
			return compareLists(m, path, before, after)
		}
	case string:
		if after, ok := right.(string); ok && m.Text(before, after) {
			return nil
		}
	case json.Number:
		if after, ok := right.(json.Number); ok && (whole(before) == whole(after) || narrow(before, after) || m.Text(string(before), string(after))) {
			return nil
		}
	default:
		if left == right {
			return nil
		}
	}
	return []Difference{{path, encode(left), encode(right)}}
}

func whole(number json.Number) string { return strings.TrimSuffix(string(number), ".0") }

func narrow(left, right json.Number) bool {
	before, beforeErr := left.Float64()
	after, afterErr := right.Float64()
	return beforeErr == nil && afterErr == nil && math.Abs(before) < 1 && float32(before) == float32(after)
}

func compareObjects(m *Matcher, path string, left, right map[string]any) []Difference {
	var differences []Difference
	seen := map[string]bool{}
	for _, key := range sortedKeys(left) {
		other := m.Translate(key)
		value, ok := right[other]
		if !ok {
			differences = append(differences, Difference{path + "." + key, encode(left[key]), "(ausente)"})
			continue
		}
		seen[other] = true
		differences = append(differences, compareValues(m, path+"."+key, left[key], value)...)
	}
	for _, key := range sortedKeys(right) {
		if !seen[key] {
			differences = append(differences, Difference{path + "." + key, "(ausente)", encode(right[key])})
		}
	}
	return differences
}

func compareLists(m *Matcher, path string, left, right []any) []Difference {
	var differences []Difference
	if strings.HasSuffix(path, ".changes") {
		left, right = byField(left), byField(right)
	}
	if len(left) != len(right) {
		differences = append(differences, Difference{path + ".length", strconv.Itoa(len(left)), strconv.Itoa(len(right))})
	}
	for index := range min(len(left), len(right)) {
		differences = append(differences, compareValues(m, path+"."+strconv.Itoa(index), left[index], right[index])...)
	}
	return differences
}

func byField(changes []any) []any {
	ordered := slices.Clone(changes)
	slices.SortStableFunc(ordered, func(left, right any) int { return strings.Compare(fieldOf(left), fieldOf(right)) })
	return ordered
}

func fieldOf(change any) string {
	object, _ := change.(map[string]any)
	name, _ := object["field"].(string)
	return name
}

func sortedKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func encode(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(raw)
}
