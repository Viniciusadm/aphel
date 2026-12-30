package payload

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

type (
	sequence struct{}
	mapping  struct{}
)

func (s *scanner) scalar() (any, error) {
	found, ok := s.peek()
	if !ok {
		return nil, s.failNext("EOF while parsing a value")
	}
	switch {
	case found == '"':
		return s.text()
	case found == 't':
		return true, s.word("true")
	case found == 'f':
		return false, s.word("false")
	case found == 'n':
		return nil, s.word("null")
	case found == '-' || found >= '0' && found <= '9':
		return s.number()
	case found == '[':
		return sequence{}, nil
	case found == '{':
		return mapping{}, nil
	}
	return nil, s.failNext("expected value")
}

func (s *scanner) anything() (any, error) {
	value, err := s.scalar()
	if err != nil {
		return nil, err
	}
	switch value.(type) {
	case sequence:
		items := []any{}
		err := s.elements(func(int) error {
			item, err := s.anything()
			items = append(items, item)
			return err
		})
		return items, err
	case mapping:
		members := map[string]any{}
		err := s.members(func(string) error { return nil }, func(key string) error {
			member, err := s.anything()
			members[key] = member
			return err
		})
		return members, err
	}
	return value, nil
}

func describe(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case bool:
		return fmt.Sprintf("boolean `%t`", value)
	case string:
		return "string " + quoted(value)
	case float64:
		return "floating point `" + float(value) + "`"
	case sequence:
		return "sequence"
	case mapping:
		return "map"
	}
	return fmt.Sprintf("integer `%d`", value)
}

func float(value float64) string {
	if size := math.Abs(value); size != 0 && (size < 1e-5 || size >= 1e16) {
		mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(value, 'e', -1, 64), "e")
		return mantissa + "e" + exponent[:1] + strings.TrimLeft(exponent[1:], "0")
	}
	text := strconv.FormatFloat(value, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}

func quoted(value string) string {
	var built strings.Builder
	built.WriteByte('"')
	for _, character := range value {
		switch character {
		case '"', '\\':
			built.WriteByte('\\')
			built.WriteRune(character)
		case '\n':
			built.WriteString(`\n`)
		case '\r':
			built.WriteString(`\r`)
		case '\t':
			built.WriteString(`\t`)
		case 0:
			built.WriteString(`\0`)
		default:
			if unicode.IsPrint(character) {
				built.WriteRune(character)
			} else {
				fmt.Fprintf(&built, `\u{%x}`, character)
			}
		}
	}
	built.WriteByte('"')
	return built.String()
}

func UnknownChoice(written string, names []string) string {
	return "unknown variant `" + written + "`, " + choices(names)
}

func choices(names []string) string {
	marked := make([]string, len(names))
	for index, name := range names {
		marked[index] = "`" + name + "`"
	}
	switch len(marked) {
	case 1:
		return "expected " + marked[0]
	case 2:
		return "expected " + marked[0] + " or " + marked[1]
	}
	return "expected one of " + strings.Join(marked, ", ")
}
