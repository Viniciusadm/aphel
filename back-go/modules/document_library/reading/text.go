package reading

import (
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/text"
)

const (
	headerLines  = 6
	shortestText = 30
)

type Text struct {
	Raw        string
	normalized string
	lines      []string
	header     string
}

func NewText(raw string) *Text {
	if utf8.RuneCountInString(strings.TrimSpace(raw)) < shortestText {
		return nil
	}
	read := &Text{Raw: raw, normalized: normalize(raw)}
	for line := range strings.Lines(raw) {
		if line = strings.TrimSpace(line); line != "" {
			read.lines = append(read.lines, normalize(line))
		}
	}
	read.header = strings.Join(read.lines[:min(len(read.lines), headerLines)], " ")
	return read
}

func normalize(written string) string {
	return strings.ToUpper(strings.Join(strings.Fields(strings.ReplaceAll(text.Fold(written), "-", " ")), " "))
}

func (r *Rule) matches(read *Text) bool {
	wanted := normalize(r.Text)
	if wanted == "" {
		return false
	}
	switch r.Scope {
	case Header:
		return strings.Contains(read.header, wanted)
	case Line:
		line := 1
		if r.Line != nil {
			line = max(int(*r.Line), 1)
		}
		return line <= len(read.lines) && strings.Contains(read.lines[line-1], wanted)
	}
	return strings.Contains(read.normalized, wanted)
}

func (k *Kind) Matches(read *Text) bool {
	optional, one := false, false
	for index := range k.Rules {
		rule := &k.Rules[index]
		found := rule.matches(read)
		if rule.Required && !found {
			return false
		}
		if !rule.Required {
			optional, one = true, one || found
		}
	}
	return len(k.Rules) > 0 && (!optional || one)
}

func Match(kinds []Kind, read *Text) *Kind {
	for index := range kinds {
		if kinds[index].Active && kinds[index].Matches(read) {
			return &kinds[index]
		}
	}
	return nil
}

func (k *Kind) Keeps(recordType string) bool { return slices.Contains(k.RecordTypes, recordType) }
