package blocks

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/payload"
)

type Object = map[string]any

type Problem struct {
	Code    string
	Field   string
	Message string
}

func (p *Problem) Error() string { return p.Message }

func wrong(code, format string, arguments ...any) error {
	return &Problem{code, "blocks", fmt.Sprintf(format, arguments...)}
}

func Decode(written string) (any, error) {
	reader := json.NewDecoder(strings.NewReader(written))
	reader.UseNumber()
	var value any
	if err := reader.Decode(&value); err != nil {
		return nil, err
	}
	if reader.More() {
		return nil, fmt.Errorf("trailing characters")
	}
	return value, nil
}

func Encode(value any) (string, error) {
	written, err := payload.Encode(value)
	return string(written), err
}

func Length(written string) int { return utf8.RuneCountInString(written) }

func only(written string, allowed func(letter byte) bool) bool {
	for index := range len(written) {
		if !allowed(written[index]) {
			return false
		}
	}
	return true
}

func lower(letter byte) bool { return letter >= 'a' && letter <= 'z' }

func digit(letter byte) bool { return letter >= '0' && letter <= '9' }

func alphanumeric(letter byte) bool { return lower(letter|0x20) || digit(letter) }

func hexadecimal(letter byte) bool {
	return digit(letter) || letter|0x20 >= 'a' && letter|0x20 <= 'f'
}

func identifier(letter byte) bool { return lower(letter) || digit(letter) || letter == '_' }

func numberText(value any) (string, bool) {
	switch number := value.(type) {
	case json.Number:
		return number.String(), true
	case float64:
		return strconv.FormatFloat(number, 'f', -1, 64), true
	case int:
		return strconv.Itoa(number), true
	}
	return "", false
}

func numeric(value any) (float64, bool) {
	written, known := numberText(value)
	if !known {
		return 0, false
	}
	number, err := strconv.ParseFloat(written, 64)
	return number, err == nil
}

func Text(value any) string {
	written, _ := value.(string)
	return written
}

func Unsigned(value any, otherwise int) int {
	written, known := numberText(value)
	if !known {
		return otherwise
	}
	number, err := strconv.ParseUint(written, 10, 32)
	if err != nil {
		return otherwise
	}
	return int(number)
}

func named(options [][2]string) []string {
	names := make([]string, len(options))
	for index, option := range options {
		names[index] = option[0]
	}
	return names
}

func sortedKeys(object Object) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
