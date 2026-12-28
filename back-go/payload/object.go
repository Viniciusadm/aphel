package payload

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
)

type field struct {
	index    []int
	name     string
	required bool
	omitted  bool
}

type shape struct {
	fields []field
	byName map[string]int
	names  []string
	strict bool
	rest   int
}

var shapes sync.Map

func shapeOf(kind reflect.Type) *shape {
	if known, ok := shapes.Load(kind); ok {
		return known.(*shape)
	}
	built := &shape{byName: map[string]int{}, rest: -1}
	built.add(kind, nil)
	shapes.Store(kind, built)
	return built
}

func (b *shape) add(kind reflect.Type, within []int) {
	for index := range kind.NumField() {
		declared := kind.Field(index)
		switch {
		case declared.Type == reflect.TypeFor[Strict]():
			b.strict = b.strict || within == nil
			continue
		case declared.Type == reflect.TypeFor[Rest]():
			b.rest = index
			continue
		case declared.Anonymous && declared.Tag.Get("json") == "" && declared.Type.Kind() == reflect.Struct:
			b.add(declared.Type, append(slices.Clone(within), index))
			continue
		}
		name, options, _ := strings.Cut(declared.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		free := declared.Type.Kind() == reflect.Pointer || strings.Contains(options, "default") ||
			reflect.PointerTo(declared.Type).Implements(optionalType)
		b.byName[name] = len(b.fields)
		b.fields = append(b.fields, field{index: append(slices.Clone(within), index), name: name, required: !free, omitted: strings.Contains(options, "omitempty")})
		b.names = append(b.names, name)
	}
}

func (s *scanner) object(target reflect.Value, found any) error {
	expected := "struct " + target.Type().Name()
	switch found.(type) {
	case mapping:
	case sequence:
		return s.sequenceAsObject(target, expected)
	default:
		return s.wrong("type", found, expected)
	}
	known := shapeOf(target.Type())
	seen := make([]bool, len(known.fields))
	setDefaults(target)
	err := s.members(func(key string) error { return s.member(known, seen, key) }, func(key string) error {
		position, ok := known.byName[key]
		if !ok {
			value, err := s.anything()
			if known.rest >= 0 && err == nil {
				remember(target.Field(known.rest), key, value)
			}
			return err
		}
		return under(key, s.decode(target.FieldByIndex(known.fields[position].index)))
	})
	if err != nil {
		return err
	}
	for index, field := range known.fields {
		if seen[index] {
			continue
		}
		if field.required {
			return &dataError{message: "missing field `" + field.name + "`" + s.place(s.at)}
		}
		if !field.omitted {
			empty(target.FieldByIndex(field.index))
		}
	}
	return s.conditional(target, known, seen)
}

func (s *scanner) conditional(target reflect.Value, known *shape, seen []bool) error {
	if !reflect.PointerTo(target.Type()).Implements(conditionalType) {
		return nil
	}
	given := func(name string) bool { return seen[known.byName[name]] }
	if name := target.Addr().Interface().(Conditional).Missing(given); name != "" {
		return &dataError{message: "missing field `" + name + "`" + s.afterKey()}
	}
	return nil
}

func remember(rest reflect.Value, key string, value any) {
	if rest.IsNil() {
		rest.Set(reflect.ValueOf(Rest{}))
	}
	rest.Interface().(Rest)[key] = value
}

func (s *scanner) member(known *shape, seen []bool, key string) error {
	position, ok := known.byName[key]
	switch {
	case !ok && known.strict:
		return &dataError{path: []string{key}, message: fmt.Sprintf("unknown field `%s`, %s", key, choices(known.names)) + s.afterKey()}
	case ok && seen[position]:
		return &dataError{message: "duplicate field `" + key + "`" + s.afterKey()}
	case ok:
		seen[position] = true
	}
	return nil
}

func (s *scanner) afterKey() string {
	if found, ok := s.peek(); ok && found == '}' {
		s.at++
	}
	return s.place(s.at)
}

func (s *scanner) sequenceAsObject(target reflect.Value, expected string) error {
	items, err := s.anything()
	if err != nil {
		return err
	}
	return &dataError{message: fmt.Sprintf("invalid length %d, expected %s with %d elements",
		len(items.([]any)), expected, len(shapeOf(target.Type()).fields)) + s.place(s.at)}
}
