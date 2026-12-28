package proposals

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/contracts/documents"
)

const (
	itemsTable documents.BlockKind = "items_table"
	pageBreak                      = documents.PageBreak

	unclosedVariable = "unclosed_variable"
	emptyVariable    = "empty_variable"
	invalidVariable  = "invalid_variable"
	inlineBlock      = "block_variable_inline"
	unknownVariable  = "unknown_variable"
)

var (
	variablePath = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
	headingShape = regexp.MustCompile(`^(#{1,3}) \s*`)
)

type run struct {
	text     string
	variable string
	bold     bool
	line     int
	column   int
}

type block struct {
	kind  documents.BlockKind
	level int
	lines [][]run
}

type issue struct {
	Line     int     `json:"line"`
	Column   int     `json:"column"`
	Code     string  `json:"code"`
	Variable *string `json:"variable"`
}

func (i issue) String() string {
	place := fmt.Sprintf("line %d, column %d: %s", i.Line, i.Column, i.Code)
	if i.Variable != nil {
		place += " {{" + *i.Variable + "}}"
	}
	return place
}

type markup struct {
	blocks []block
	issues []issue
	open   *block
}

func parse(body string) *markup {
	parsed := &markup{}
	number := 0
	for raw := range strings.SplitSeq(body, "\n") {
		number++
		parsed.read(raw, number)
	}
	parsed.close()
	return parsed
}

func (m *markup) read(raw string, number int) {
	written := strings.TrimSpace(raw)
	first := utf8.RuneCountInString(raw[:len(raw)-len(strings.TrimLeftFunc(raw, unicode.IsSpace))]) + 1
	if written == "" {
		m.close()
		return
	}
	if kind := directive(written); kind != "" {
		m.add(block{kind: kind})
		return
	}
	if shape := headingShape.FindStringSubmatch(written); shape != nil {
		level := len(shape[1])
		m.add(block{kind: documents.Heading, level: level, lines: [][]run{m.inline(written[len(shape[0]):], number, first+level+1)}})
		return
	}
	if written[0] == '-' || written[0] == '*' {
		if item, listed := strings.CutPrefix(written[1:], " "); listed {
			m.extend(documents.List, m.inline(strings.TrimSpace(item), number, first+2))
			return
		}
	}
	m.extend(documents.Paragraph, m.inline(written, number, first))
}

func directive(written string) documents.BlockKind {
	if written == "---" {
		return documents.Rule
	}
	inner, opened := strings.CutPrefix(written, "{{")
	inner, closed := strings.CutSuffix(inner, "}}")
	if kind := documents.BlockKind(strings.TrimSpace(inner)); opened && closed && (kind == itemsTable || kind == pageBreak) {
		return kind
	}
	return ""
}

func (m *markup) close() {
	if m.open != nil {
		m.blocks = append(m.blocks, *m.open)
		m.open = nil
	}
}

func (m *markup) add(whole block) {
	m.close()
	m.blocks = append(m.blocks, whole)
}

func (m *markup) extend(kind documents.BlockKind, line []run) {
	if m.open == nil || m.open.kind != kind {
		m.close()
		m.open = &block{kind: kind}
	}
	m.open.lines = append(m.open.lines, line)
}

func (m *markup) refuse(line, column int, code, variable string) {
	refused := issue{Line: line, Column: column, Code: code}
	if variable != "" {
		refused.Variable = &variable
	}
	m.issues = append(m.issues, refused)
}

func (m *markup) inline(written string, line, column int) []run {
	runs, bold := []run{}, false
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			runs = append(runs, run{text: text.String(), bold: bold})
			text.Reset()
		}
	}
	for written != "" {
		taken := 1
		switch {
		case written[0] == '\\' && len(written) > 1 && strings.IndexByte(`*{}\`, written[1]) >= 0:
			text.WriteByte(written[1])
			taken = 2
		case strings.HasPrefix(written, "**"):
			flush()
			bold, taken = !bold, 2
		case strings.HasPrefix(written, "{{"):
			inner, _, closed := strings.Cut(written[2:], "}}")
			if !closed {
				m.refuse(line, column, unclosedVariable, "")
				text.WriteString(written)
				taken = len(written)
				break
			}
			flush()
			if path := strings.TrimSpace(inner); m.accepts(path, line, column) {
				runs = append(runs, run{variable: path, bold: bold, line: line, column: column})
			}
			taken = len(inner) + 4
		default:
			_, taken = utf8.DecodeRuneInString(written)
			text.WriteString(written[:taken])
		}
		column += utf8.RuneCountInString(written[:taken])
		written = written[taken:]
	}
	flush()
	return runs
}

func (m *markup) accepts(path string, line, column int) bool {
	code := ""
	switch kind := documents.BlockKind(path); {
	case path == "":
		code = emptyVariable
	case !variablePath.MatchString(path):
		code = invalidVariable
	case kind == itemsTable, kind == pageBreak:
		code = inlineBlock
	default:
		return true
	}
	m.refuse(line, column, code, path)
	return false
}

func (m *markup) check(known *catalog) []issue {
	found := slices.Clone(m.issues)
	for _, part := range m.blocks {
		for _, line := range part.lines {
			for _, piece := range line {
				if piece.variable != "" && !known.has(piece.variable) {
					found = append(found, issue{piece.line, piece.column, unknownVariable, &piece.variable})
				}
			}
		}
	}
	slices.SortStableFunc(found, func(left, right issue) int {
		if left.Line != right.Line {
			return left.Line - right.Line
		}
		return left.Column - right.Column
	})
	return found
}
