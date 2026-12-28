package native

import (
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/field"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const (
	LongText = 10_000

	longestChoice = 64
)

func tooLong(longest int) error {
	return field.Problem("must have at most " + strconv.Itoa(longest) + " characters")
}

func Text(longest int) records.Parser {
	return func(text string) (any, error) {
		if utf8.RuneCountInString(text) > longest {
			return nil, tooLong(longest)
		}
		return text, nil
	}
}

func OneOf(choices []field.Choice) records.Parser {
	return func(text string) (any, error) {
		for _, choice := range choices {
			if choice.Value == text {
				return text, nil
			}
		}
		if utf8.RuneCountInString(text) > longestChoice {
			return nil, tooLong(longestChoice)
		}
		return nil, field.Problem("is not a valid option")
	}
}

func Masked(mask field.Mask) records.Parser {
	return func(text string) (any, error) {
		normalized, ok := mask.Normalize(text)
		if !ok {
			return nil, field.Problem("must be a valid " + string(mask))
		}
		return normalized, nil
	}
}

func InputOf(entity *record.Entity, request any, custom *record.Values, contributed payload.Rest) *records.Input {
	values := record.Values{}
	written(reflect.ValueOf(request).Elem(), values)
	for key, value := range contributed {
		if known := entity.Field(key); known != nil && known.Contributed() && known.Writable() {
			values[key] = value
		}
	}
	input := &records.Input{Values: values, Custom: record.Values{}}
	if custom != nil {
		input.Custom = *custom
	}
	return input
}

func written(request reflect.Value, values record.Values) {
	for index := range request.NumField() {
		declared, value := request.Type().Field(index), request.Field(index)
		if declared.Anonymous && declared.Type.Kind() == reflect.Struct {
			written(value, values)
			continue
		}
		if value.Kind() != reflect.Struct || !value.FieldByName("Set").IsValid() || !value.FieldByName("Set").Bool() {
			continue
		}
		key, _, _ := strings.Cut(declared.Tag.Get("json"), ",")
		if values[key] = nil; !value.FieldByName("Value").IsNil() {
			values[key] = plain(value.FieldByName("Value").Elem())
		}
	}
}

func plain(value reflect.Value) any {
	if value.Kind() == reflect.String {
		return value.String()
	}
	return value.Interface()
}
