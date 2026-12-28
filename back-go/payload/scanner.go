package payload

import (
	"bytes"
	"fmt"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

const maxDepth = 128

type syntaxError struct{ message string }

func (e *syntaxError) Error() string { return e.message }

type scanner struct {
	input []byte
	at    int
	depth int
}

func (s *scanner) place(offset int) string {
	offset = min(offset, len(s.input))
	read := s.input[:offset]
	return fmt.Sprintf(" at line %d column %d", bytes.Count(read, []byte{'\n'})+1, offset-bytes.LastIndexByte(read, '\n')-1)
}

func (s *scanner) fail(message string) error {
	return &syntaxError{message + s.place(s.at)}
}

func (s *scanner) failNext(message string) error {
	return &syntaxError{message + s.place(s.at+1)}
}

func (s *scanner) peek() (byte, bool) {
	for s.at < len(s.input) {
		switch s.input[s.at] {
		case ' ', '\n', '\t', '\r':
			s.at++
		default:
			return s.input[s.at], true
		}
	}
	return 0, false
}

func (s *scanner) next() (byte, bool) {
	if s.at >= len(s.input) {
		return 0, false
	}
	s.at++
	return s.input[s.at-1], true
}

func (s *scanner) enter() error {
	s.depth++
	if s.depth >= maxDepth {
		return s.failNext("recursion limit exceeded")
	}
	s.at++
	return nil
}

func (s *scanner) leave() {
	s.depth--
	s.at++
}

func (s *scanner) word(expected string) error {
	for index := range len(expected) {
		found, ok := s.next()
		if !ok {
			return s.fail("EOF while parsing a value")
		}
		if found != expected[index] {
			return s.fail("expected ident")
		}
	}
	return nil
}

func (s *scanner) elements(each func(index int) error) error {
	if err := s.enter(); err != nil {
		return err
	}
	for index := 0; ; index++ {
		found, ok := s.peek()
		switch {
		case !ok:
			return s.failNext("EOF while parsing a list")
		case found == ']':
			s.leave()
			return nil
		case index > 0 && found != ',':
			return s.failNext("expected `,` or `]`")
		case index > 0:
			s.at++
			if found, ok = s.peek(); !ok {
				return s.failNext("EOF while parsing a value")
			} else if found == ']' {
				return s.failNext("trailing comma")
			}
		}
		if err := each(index); err != nil {
			return err
		}
	}
}

func (s *scanner) members(accept func(key string) error, value func(key string) error) error {
	if err := s.enter(); err != nil {
		return err
	}
	for first := true; ; first = false {
		found, ok := s.peek()
		switch {
		case !ok:
			return s.failNext("EOF while parsing an object")
		case found == '}':
			s.leave()
			return nil
		case !first && found != ',':
			return s.failNext("expected `,` or `}`")
		case !first:
			s.at++
			if found, ok = s.peek(); !ok {
				return s.failNext("EOF while parsing a value")
			} else if found == '}' {
				return s.failNext("trailing comma")
			}
		}
		if found != '"' {
			return s.failNext("key must be a string")
		}
		key, err := s.text()
		if err != nil {
			return err
		}
		if err := accept(key); err != nil {
			return err
		}
		if found, ok = s.peek(); !ok {
			return s.failNext("EOF while parsing an object")
		} else if found != ':' {
			return s.failNext("expected `:`")
		}
		s.at++
		if err := value(key); err != nil {
			return err
		}
	}
}

func (s *scanner) text() (string, error) {
	s.at++
	start := s.at
	var built []byte
	for {
		found, ok := s.next()
		switch {
		case !ok:
			return "", s.fail("EOF while parsing a string")
		case found == '"':
			plain := s.input[start : s.at-1]
			if built != nil {
				plain = append(built, plain...)
			}
			if !utf8.Valid(plain) {
				return "", s.fail("invalid unicode code point")
			}
			return string(plain), nil
		case found == '\\':
			built = append(built, s.input[start:s.at-1]...)
			decoded, err := s.escape()
			if err != nil {
				return "", err
			}
			built = utf8.AppendRune(built, decoded)
			start = s.at
		case found < 0x20:
			return "", s.fail("control character (\\u0000-\\u001F) found while parsing a string")
		}
	}
}

var escapes = map[byte]rune{'"': '"', '\\': '\\', '/': '/', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t'}

func (s *scanner) escape() (rune, error) {
	found, ok := s.next()
	if !ok {
		return 0, s.fail("EOF while parsing a string")
	}
	if decoded, known := escapes[found]; known {
		return decoded, nil
	}
	if found != 'u' {
		return 0, s.fail("invalid escape")
	}
	first, err := s.hex()
	if err != nil || !utf16.IsSurrogate(first) {
		return first, err
	}
	if first >= 0xDC00 {
		return 0, s.fail("lone leading surrogate in hex escape")
	}
	for _, expected := range []byte(`\u`) {
		found, ok := s.next()
		if !ok {
			return 0, s.fail("EOF while parsing a string")
		}
		if found != expected {
			return 0, s.fail("unexpected end of hex escape")
		}
	}
	second, err := s.hex()
	if err != nil {
		return 0, err
	}
	decoded := utf16.DecodeRune(first, second)
	if decoded == utf8.RuneError {
		return 0, s.fail("lone leading surrogate in hex escape")
	}
	return decoded, nil
}

func (s *scanner) hex() (rune, error) {
	if s.at+4 > len(s.input) {
		s.at = len(s.input)
		return 0, s.fail("EOF while parsing a string")
	}
	digits := string(s.input[s.at : s.at+4])
	s.at += 4
	value, err := strconv.ParseUint(digits, 16, 32)
	if err != nil {
		return 0, s.fail("invalid escape")
	}
	return rune(value), nil
}

func (s *scanner) digits() int {
	start := s.at
	for s.at < len(s.input) && s.input[s.at] >= '0' && s.input[s.at] <= '9' {
		s.at++
	}
	return s.at - start
}

func (s *scanner) badNumber() error {
	if s.at >= len(s.input) {
		return s.failNext("EOF while parsing a value")
	}
	return s.failNext("invalid number")
}

func (s *scanner) has(characters string) bool {
	return s.at < len(s.input) && bytes.IndexByte([]byte(characters), s.input[s.at]) >= 0
}

func (s *scanner) number() (any, error) {
	start := s.at
	if s.has("-") {
		s.at++
	}
	zero := s.has("0")
	if count := s.digits(); count == 0 {
		return nil, s.badNumber()
	} else if zero && count > 1 {
		s.at -= count - 1
		return nil, s.badNumber()
	}
	whole := true
	if s.has(".") {
		whole = false
		s.at++
		if s.digits() == 0 {
			return nil, s.badNumber()
		}
	}
	if s.has("eE") {
		whole = false
		s.at++
		if s.has("+-") {
			s.at++
		}
		if s.digits() == 0 {
			return nil, s.badNumber()
		}
	}
	literal := string(s.input[start:s.at])
	if whole {
		if value, err := strconv.ParseInt(literal, 10, 64); err == nil && literal != "-0" {
			return value, nil
		}
		if value, err := strconv.ParseUint(literal, 10, 64); err == nil {
			return value, nil
		}
	}
	value, err := strconv.ParseFloat(literal, 64)
	if err != nil {
		return nil, s.fail("number out of range")
	}
	return value, nil
}
