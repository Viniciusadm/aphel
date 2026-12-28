package payload

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"aphel/fault"
)

type Strict struct{}

type Rest map[string]any

type Optional[T any] struct {
	Set   bool
	Value *T
}

func (o *Optional[T]) target() reflect.Value {
	o.Set = true
	return reflect.ValueOf(&o.Value).Elem()
}

type optional interface{ target() reflect.Value }

type Choice interface{ Choices() []string }

type Accepting interface{ Accept(value any) error }

type Defaulting interface{ Defaults() }

type Conditional interface {
	Missing(given func(name string) bool) string
}

type dataError struct {
	path    []string
	message string
}

func (e *dataError) Error() string { return e.message }

type Misplaced struct {
	Key     string
	Problem string
}

func (m *Misplaced) Error() string { return m.Problem }

func Decode(input []byte, target any) error {
	reader := &scanner{input: input}
	err := reader.decode(reflect.ValueOf(target).Elem())
	var data *dataError
	if errors.As(err, &data) && len(data.path) > 0 {
		return fault.Field("the request body has invalid fields", strings.Join(data.path, "."), data.message)
	}
	if err != nil {
		return fault.New(fault.Validation, "", "invalid JSON body: "+err.Error())
	}
	return nil
}

var position = regexp.MustCompile(` at line \d+ column \d+$`)

func DecodeText(input []byte, target any, subject string) error {
	return decoded(input, target, subject, error.Error)
}

func DecodeValues(input []byte, target any, subject string) error {
	return decoded(input, target, subject, func(err error) string { return position.ReplaceAllString(err.Error(), "") })
}

func decoded(input []byte, target any, subject string, written func(error) string) error {
	reader := &scanner{input: input}
	if err := reader.decode(reflect.ValueOf(target).Elem()); err != nil {
		return fault.New(fault.Validation, "", "invalid "+subject+": "+written(err))
	}
	return nil
}

func (s *scanner) accept(target Accepting) error {
	value, err := s.anything()
	if err != nil {
		return err
	}
	if err := target.Accept(value); err != nil {
		if following, _ := s.peek(); following == '}' && !textual(target) {
			s.at++
		}
		if misplaced, known := errors.AsType[*Misplaced](err); known {
			return &dataError{message: misplaced.Problem + s.place(s.at-1), path: []string{misplaced.Key}}
		}
		return &dataError{message: err.Error() + s.place(s.at)}
	}
	return nil
}

func textual(target Accepting) bool {
	_, id := target.(*UUID)
	return id
}

func (s *scanner) raw(target reflect.Value) error {
	s.peek()
	start := s.at
	_, err := s.anything()
	target.SetBytes(s.input[start:s.at])
	return err
}

func (s *scanner) own(target json.Unmarshaler) error {
	s.peek()
	start := s.at
	if _, err := s.anything(); err != nil {
		return err
	}
	if err := target.UnmarshalJSON(s.input[start:s.at]); err != nil {
		return &dataError{message: err.Error() + s.place(s.at)}
	}
	return nil
}

func under(name string, err error) error {
	var data *dataError
	if errors.As(err, &data) {
		data.path = append([]string{name}, data.path...)
	}
	return err
}

func (s *scanner) wrong(kind string, found any, expected string) error {
	return &dataError{message: fmt.Sprintf("invalid %s: %s, expected %s", kind, describe(found), expected) + s.place(s.at)}
}

var (
	optionalType    = reflect.TypeFor[optional]()
	choiceType      = reflect.TypeFor[Choice]()
	defaultingType  = reflect.TypeFor[Defaulting]()
	conditionalType = reflect.TypeFor[Conditional]()
	acceptingType   = reflect.TypeFor[Accepting]()
	ownType         = reflect.TypeFor[json.Unmarshaler]()
	rawType         = reflect.TypeFor[json.RawMessage]()
)

func (s *scanner) decode(target reflect.Value) error {
	kind := target.Type()
	switch {
	case reflect.PointerTo(kind).Implements(optionalType):
		return s.decode(target.Addr().Interface().(optional).target())
	case kind.Kind() == reflect.Pointer:
		return s.nullable(target)
	case kind.Kind() == reflect.Interface:
		value, err := s.anything()
		if err == nil && value != nil {
			target.Set(reflect.ValueOf(value))
		}
		return err
	case reflect.PointerTo(kind).Implements(acceptingType):
		return s.accept(target.Addr().Interface().(Accepting))
	case kind == rawType:
		return s.raw(target)
	case kind == momentType:
		return s.moment(target)
	case kind.Implements(choiceType):
		return s.choice(target)
	case kind.Kind() == reflect.Struct && reflect.PointerTo(kind).Implements(ownType):
		return s.own(target.Addr().Interface().(json.Unmarshaler))
	}
	found, err := s.scalar()
	if err != nil {
		return err
	}
	switch kind.Kind() {
	case reflect.String:
		return assign(s, target.SetString, found, "a string")
	case reflect.Bool:
		return assign(s, target.SetBool, found, "a boolean")
	case reflect.Float32, reflect.Float64:
		return s.decimal(target, found)
	case reflect.Slice:
		return s.list(target, found)
	case reflect.Array:
		return s.tuple(target, found)
	case reflect.Map:
		return s.dictionary(target, found)
	case reflect.Struct:
		return s.object(target, found)
	}
	return s.integer(target, found)
}

func assign[T any](s *scanner, set func(T), found any, expected string) error {
	value, ok := found.(T)
	if !ok {
		return s.wrong("type", found, expected)
	}
	set(value)
	return nil
}

func (s *scanner) nullable(target reflect.Value) error {
	if found, ok := s.peek(); ok && found == 'n' {
		target.SetZero()
		return s.word("null")
	}
	value := reflect.New(target.Type().Elem())
	target.Set(value)
	return s.decode(value.Elem())
}

func (s *scanner) choice(target reflect.Value) error {
	if found, ok := s.peek(); !ok {
		return s.failNext("EOF while parsing a value")
	} else if found != '"' {
		return s.failNext("expected value")
	}
	value, err := s.text()
	if err != nil {
		return err
	}
	names := target.Interface().(Choice).Choices()
	for _, name := range names {
		if name == value {
			target.SetString(value)
			return nil
		}
	}
	return &dataError{message: UnknownChoice(value, names) + s.place(s.at)}
}

func (s *scanner) decimal(target reflect.Value, found any) error {
	switch value := found.(type) {
	case float64:
		target.SetFloat(value)
	case int64:
		target.SetFloat(float64(value))
	case uint64:
		target.SetFloat(float64(value))
	default:
		return s.wrong("type", found, "f"+strconv.Itoa(target.Type().Bits()))
	}
	return nil
}

func (s *scanner) integer(target reflect.Value, found any) error {
	bits := strconv.Itoa(target.Type().Bits())
	if target.CanInt() {
		switch value := found.(type) {
		case int64:
			if !target.OverflowInt(value) {
				target.SetInt(value)
				return nil
			}
			return s.wrong("value", found, "i"+bits)
		case uint64:
			return s.wrong("value", found, "i"+bits)
		}
		return s.wrong("type", found, "i"+bits)
	}
	switch value := found.(type) {
	case int64:
		if value >= 0 && !target.OverflowUint(uint64(value)) {
			target.SetUint(uint64(value))
			return nil
		}
		return s.wrong("value", found, "u"+bits)
	case uint64:
		if value <= math.MaxUint64 && !target.OverflowUint(value) {
			target.SetUint(value)
			return nil
		}
		return s.wrong("value", found, "u"+bits)
	}
	return s.wrong("type", found, "u"+bits)
}

func (s *scanner) list(target reflect.Value, found any) error {
	if _, ok := found.(sequence); !ok {
		return s.wrong("type", found, "a sequence")
	}
	target.Set(reflect.MakeSlice(target.Type(), 0, 0))
	return s.elements(func(index int) error {
		item := reflect.New(target.Type().Elem()).Elem()
		if err := s.decode(item); err != nil {
			return under(strconv.Itoa(index), err)
		}
		target.Set(reflect.Append(target, item))
		return nil
	})
}

func (s *scanner) tuple(target reflect.Value, found any) error {
	size := target.Len()
	expected := "a tuple of size " + strconv.Itoa(size)
	if _, ok := found.(sequence); !ok {
		return s.wrong("type", found, expected)
	}
	count := 0
	err := s.elements(func(index int) error {
		if index >= size {
			return &dataError{message: "trailing characters" + s.place(s.at)}
		}
		count++
		return under(strconv.Itoa(index), s.decode(target.Index(index)))
	})
	if err == nil && count < size {
		return &dataError{message: "invalid length " + strconv.Itoa(count) + ", expected " + expected + s.place(s.at)}
	}
	return err
}

func (s *scanner) dictionary(target reflect.Value, found any) error {
	if _, ok := found.(mapping); !ok {
		return s.wrong("type", found, "a map")
	}
	target.Set(reflect.MakeMap(target.Type()))
	return s.members(func(string) error { return nil }, func(key string) error {
		item := reflect.New(target.Type().Elem()).Elem()
		if err := s.decode(item); err != nil {
			return under(key, err)
		}
		target.SetMapIndex(reflect.ValueOf(key).Convert(target.Type().Key()), item)
		return nil
	})
}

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

func setDefaults(target reflect.Value) {
	if reflect.PointerTo(target.Type()).Implements(defaultingType) {
		target.Addr().Interface().(Defaulting).Defaults()
	}
}

func empty(target reflect.Value) {
	switch target.Kind() {
	case reflect.Slice:
		if target.IsNil() && target.Type() != rawType {
			target.Set(reflect.MakeSlice(target.Type(), 0, 0))
		}
	case reflect.Map:
		if target.IsNil() {
			target.Set(reflect.MakeMap(target.Type()))
		}
	case reflect.Struct:
		setDefaults(target)
		for _, inner := range shapeOf(target.Type()).fields {
			if !inner.required && !inner.omitted {
				empty(target.FieldByIndex(inner.index))
			}
		}
	}
}

func Convert(value, target any) error {
	written, err := Encode(value)
	if err != nil {
		return err
	}
	reader := &scanner{input: written}
	if err := reader.decode(reflect.ValueOf(target).Elem()); err != nil {
		return errors.New(position.ReplaceAllString(err.Error(), ""))
	}
	return nil
}
