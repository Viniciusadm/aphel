package main

import (
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const clockTolerance = 10 * time.Second

type tokenKind int

const (
	literal tokenKind = iota
	identifier
	moment
	epoch
	password
	opaque
	drawing
	measured
)

type token struct {
	kind tokenKind
	text string
}

var dynamicPattern = regexp.MustCompile(strings.Join([]string{
	`(\$argon2[A-Za-z0-9$=,+/]+)`,
	`([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})`,
	`(\b(?:aphel|apc)_[0-9a-f]{8}\b|\bf_[0-9a-f]{32}\b)`,
	`([0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]+)?(?:Z|[+-][0-9]{2}:[0-9]{2})?)`,
	`(\b(?:1[6-9]|2[01])[0-9]{8}(?:[0-9]{3}){0,2}\b)`,
	`(\b[A-Z2-7]{32}\b)`,
	`([A-Za-z0-9_+/-]{32,}={0,2})`,
	`(\b[A-HJ-NP-Z2-9]{4}-[A-HJ-NP-Z2-9]{4}\b)`,
	`(\b[a-hjkmnp-z2-9]{5}-[a-hjkmnp-z2-9]{5}\b)`,
	`(\?v=[0-9a-f]{12}\b)`,
	`(\bui-[0-9a-f]{12}\b)`,
	`(<\?xml[^\n]*</svg>)`,
	`(\b[0-9]+ ms\b)`,
	`(\bnav-[0-9a-f]{8}\b)`,
	`([A-Z][a-z]{2}, [0-9]{2} [A-Z][a-z]{2} [0-9]{4} [0-9]{2}:[0-9]{2}:[0-9]{2} (?:\+0000|GMT))`,
	`(expected struct [A-Za-z]+|Connection error: Connection refused \(os error 111\)|dial tcp [0-9.:]+: connect: connection refused)`,
	`(\b20[0-9]{6}-[0-9]{6}\b)`,
}, "|"))

var dynamicKinds = []tokenKind{password, identifier, identifier, moment, epoch, identifier, opaque, identifier, identifier, identifier, identifier, drawing, measured, identifier, moment, measured, moment}

type pair struct{ left, right string }

type Matcher struct {
	forward  map[string]string
	backward map[string]string
}

func NewMatcher() *Matcher {
	return &Matcher{forward: map[string]string{}, backward: map[string]string{}}
}

func (m *Matcher) Translate(left string) string {
	var output strings.Builder
	for _, part := range tokenize(left) {
		if right, ok := m.forward[part.text]; ok && part.kind != literal {
			output.WriteString(right)
			continue
		}
		output.WriteString(part.text)
	}
	return output.String()
}

func (m *Matcher) Text(left, right string) bool {
	pairs, ok := m.try(left, right, nil)
	if ok {
		m.bind(pairs)
	}
	return ok
}

func (m *Matcher) bind(pairs []pair) {
	for _, bound := range pairs {
		m.forward[bound.left] = bound.right
		m.backward[bound.right] = bound.left
	}
}

func (m *Matcher) try(left, right string, pending []pair) ([]pair, bool) {
	before, after := tokenize(left), tokenize(right)
	if len(before) != len(after) {
		return pending, false
	}
	for index := range before {
		l, r := before[index], after[index]
		if l.kind != r.kind {
			return pending, false
		}
		switch l.kind {
		case identifier, opaque:
			var ok bool
			if pending, ok = m.tryIdentity(l, r, pending); !ok {
				return pending, false
			}
		case measured:
		case moment:
			if !sameMoment(l.text, r.text) {
				return pending, false
			}
		case epoch:
			if !sameEpoch(l.text, r.text) {
				return pending, false
			}
		case password:
			if passwordParameters(l.text) != passwordParameters(r.text) {
				return pending, false
			}
		case drawing:
		default:
			if l.text != r.text {
				return pending, false
			}
		}
	}
	return pending, true
}

func (m *Matcher) tryIdentity(left, right token, pending []pair) ([]pair, bool) {
	if len(left.text) != len(right.text) {
		return pending, false
	}
	known, leftBound := m.forward[left.text]
	owner, rightBound := m.backward[right.text]
	for _, bound := range pending {
		if bound.left == left.text {
			known, leftBound = bound.right, true
		}
		if bound.right == right.text {
			owner, rightBound = bound.left, true
		}
	}
	if leftBound || rightBound {
		return pending, known == right.text && owner == left.text
	}
	return append(pending, pair{left.text, right.text}), true
}

func tokenize(text string) []token {
	var tokens []token
	position := 0
	for _, match := range dynamicPattern.FindAllStringSubmatchIndex(text, -1) {
		kind := literal
		for group, candidate := range dynamicKinds {
			if match[2+2*group] >= 0 {
				kind = candidate
			}
		}
		value := text[match[0]:match[1]]
		if kind == opaque && !looksRandom(value) && !isCursor(value) {
			continue
		}
		if match[0] > position {
			tokens = append(tokens, token{literal, text[position:match[0]]})
		}
		tokens = append(tokens, token{kind, value})
		position = match[1]
	}
	if position < len(text) {
		tokens = append(tokens, token{literal, text[position:]})
	}
	return tokens
}

func isCursor(text string) bool {
	content, err := hex.DecodeString(text)
	digits := 0
	for digits < len(content) && content[digits] >= '0' && content[digits] <= '9' {
		digits++
	}
	return err == nil && digits > 0 && digits < len(content) && content[digits] == '|'
}

var hexadecimal = regexp.MustCompile(`^(?:[0-9a-f]{32}|[0-9a-f]{40}|[0-9a-f]{64})$`)

func looksRandom(text string) bool {
	var classes [5]int
	changes, previous := 0, 0
	for _, character := range text {
		class := characterClass(character)
		classes[class]++
		if class != previous {
			changes++
		}
		previous = class
	}
	if classes[digit] >= 3 && classes[lower] >= 3 && hexadecimal.MatchString(text) {
		return true
	}
	if classes[digit] >= 3 {
		return changes*4 >= len(text)
	}
	return classes[lower] >= 4 && classes[upper] >= 4 && changes*3 >= len(text)
}

const (
	digit = iota + 1
	lower
	upper
	symbol
)

func characterClass(character rune) int {
	switch {
	case character >= '0' && character <= '9':
		return digit
	case character >= 'a' && character <= 'z':
		return lower
	case character >= 'A' && character <= 'Z':
		return upper
	}
	return symbol
}

func passwordParameters(hash string) string {
	parts := strings.Split(hash, "$")
	if len(parts) < 2 {
		return hash
	}
	return strings.Join(parts[:len(parts)-2], "$")
}

func sameMoment(left, right string) bool {
	if shape(left) != shape(right) {
		return false
	}
	before, beforeErr := parseMoment(left)
	after, afterErr := parseMoment(right)
	if beforeErr != nil || afterErr != nil {
		return left == right
	}
	return before.Sub(after).Abs() <= clockTolerance
}

var wholeMilliseconds = regexp.MustCompile(`(\.[0-9]{3})(Z|[+-]|$)`)

var finerThanMicroseconds = regexp.MustCompile(`(\.[0-9]{6})[0-9]+`)

func shape(text string) string {
	text = wholeMilliseconds.ReplaceAllString(finerThanMicroseconds.ReplaceAllString(text, "$1"), "${1}000$2")
	return strings.Map(func(character rune) rune {
		if character >= '0' && character <= '9' {
			return '0'
		}
		return character
	}, text)
}

func parseMoment(text string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC1123Z, strings.Replace(text, "GMT", "+0000", 1)); err == nil {
		return parsed, nil
	}
	if parsed, err := time.Parse("20060102-150405", text); err == nil {
		return parsed, nil
	}
	text = strings.Replace(text, " ", "T", 1)
	if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
		return parsed, nil
	}
	return time.Parse("2006-01-02T15:04:05.999999999", text)
}

func sameEpoch(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	before, beforeErr := strconv.ParseInt(left, 10, 64)
	after, afterErr := strconv.ParseInt(right, 10, 64)
	if beforeErr != nil || afterErr != nil {
		return false
	}
	unit := int64(1)
	for range (len(left) - 10) / 3 {
		unit *= 1000
	}
	return max(before-after, after-before) <= int64(clockTolerance/time.Second)*unit
}
