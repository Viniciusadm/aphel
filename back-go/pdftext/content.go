package pdftext

import (
	"bytes"
	"encoding/hex"
	"strconv"
	"strings"
)

type (
	name     string
	operator string
	literal  string
	closing  byte
)

const (
	blank      = "\x00\t\n\f\r "
	delimiters = blank + "()<>[]{}/%"
	deepest    = 32
)

type reader struct {
	content []byte
	at      int
}

func operations(content []byte, run func(operator string, operands []any)) {
	source := &reader{content: content}
	var operands []any
	for {
		token, more := source.next(0)
		if !more {
			return
		}
		switch found := token.(type) {
		case closing:
		case operator:
			if found == "ID" {
				source.skipImage()
			}
			run(string(found), operands)
			operands = nil
		default:
			operands = append(operands, token)
		}
	}
}

func (r *reader) skipBlank() {
	for r.at < len(r.content) {
		switch letter := r.content[r.at]; {
		case letter == '%':
			for r.at < len(r.content) && r.content[r.at] != '\n' && r.content[r.at] != '\r' {
				r.at++
			}
		case strings.IndexByte(blank, letter) >= 0:
			r.at++
		default:
			return
		}
	}
}

func (r *reader) next(depth int) (token any, more bool) {
	r.skipBlank()
	if r.at >= len(r.content) {
		return nil, false
	}
	letter := r.content[r.at]
	r.at++
	switch letter {
	case '(':
		return r.text(), true
	case '/':
		return name(unescaped(r.word())), true
	case '[':
		return r.list(depth, ']'), true
	case '<':
		if r.at < len(r.content) && r.content[r.at] == '<' {
			r.at++
			return dictionary(r.list(depth, '>')), true
		}
		return r.hexadecimal(), true
	case '>':
		if r.at < len(r.content) && r.content[r.at] == '>' {
			r.at++
		}
		return closing('>'), true
	case ']', '{', '}', ')':
		return closing(letter), true
	}
	r.at--
	written := r.word()
	if number, err := strconv.ParseFloat(written, 64); err == nil {
		return number, true
	}
	return operator(written), true
}

func (r *reader) word() string {
	from := r.at
	for r.at < len(r.content) && strings.IndexByte(delimiters, r.content[r.at]) < 0 {
		r.at++
	}
	return string(r.content[from:r.at])
}

func (r *reader) list(depth int, end closing) []any {
	items := []any{}
	for depth < deepest {
		item, more := r.next(depth + 1)
		if !more || item == end {
			break
		}
		items = append(items, item)
	}
	return items
}

func dictionary(items []any) map[name]any {
	found := map[name]any{}
	for index := 0; index+1 < len(items); index += 2 {
		if key, valid := items[index].(name); valid {
			found[key] = items[index+1]
		}
	}
	return found
}

func (r *reader) text() literal {
	var written []byte
	for open := 1; r.at < len(r.content); {
		letter := r.content[r.at]
		r.at++
		switch letter {
		case '(':
			open++
		case ')':
			if open--; open == 0 {
				return literal(written)
			}
		case '\\':
			written = r.escape(written)
			continue
		}
		written = append(written, letter)
	}
	return literal(written)
}

func (r *reader) escape(written []byte) []byte {
	if r.at >= len(r.content) {
		return written
	}
	letter := r.content[r.at]
	r.at++
	if place := strings.IndexByte("nrtbf", letter); place >= 0 {
		return append(written, "\n\r\t\b\f"[place])
	}
	switch {
	case letter == '\n':
		return written
	case letter == '\r':
		if r.at < len(r.content) && r.content[r.at] == '\n' {
			r.at++
		}
		return written
	case letter < '0' || letter > '7':
		return append(written, letter)
	}
	code := int(letter - '0')
	for range 2 {
		if r.at >= len(r.content) || r.content[r.at] < '0' || r.content[r.at] > '7' {
			break
		}
		code = code*8 + int(r.content[r.at]-'0')
		r.at++
	}
	return append(written, byte(code))
}

func (r *reader) hexadecimal() literal {
	end := bytes.IndexByte(r.content[r.at:], '>')
	if end < 0 {
		end = len(r.content) - r.at
	}
	digits := strings.Map(func(letter rune) rune {
		if strings.ContainsRune("0123456789abcdefABCDEF", letter) {
			return letter
		}
		return -1
	}, string(r.content[r.at:r.at+end]))
	r.at = min(r.at+end+1, len(r.content))
	if len(digits)%2 == 1 {
		digits += "0"
	}
	written, _ := hex.DecodeString(digits)
	return literal(written)
}

func (r *reader) skipImage() {
	for r.at < len(r.content) {
		end := bytes.Index(r.content[r.at:], []byte("EI"))
		if end < 0 {
			r.at = len(r.content)
			return
		}
		r.at += end + 2
		before := r.at < 3 || strings.IndexByte(blank, r.content[r.at-3]) >= 0
		after := r.at == len(r.content) || strings.IndexByte(blank, r.content[r.at]) >= 0
		if before && after {
			return
		}
	}
}

func unescaped(written string) string {
	if !strings.Contains(written, "#") {
		return written
	}
	var plain []byte
	for index := 0; index < len(written); index++ {
		if written[index] == '#' && index+2 < len(written) {
			if code, err := strconv.ParseUint(written[index+1:index+3], 16, 8); err == nil {
				plain = append(plain, byte(code))
				index += 2
				continue
			}
		}
		plain = append(plain, written[index])
	}
	return string(plain)
}
