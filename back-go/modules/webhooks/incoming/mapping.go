package incoming

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

const (
	longestPath = 200
	opening     = "{{"
	closing     = "}}"
)

type step struct {
	key   string
	index int
	item  bool
}

type path []step

func parsePath(written string) (path, error) {
	written = strings.TrimSpace(written)
	if len(written) > longestPath {
		return nil, fmt.Errorf("must have at most %d characters", longestPath)
	}
	rest, rooted := strings.CutPrefix(written, "$")
	if !rooted {
		return nil, errors.New("must start with $")
	}
	var parsed path
	for rest != "" {
		next, following, err := nextStep(rest, written)
		if err != nil {
			return nil, err
		}
		parsed, rest = append(parsed, next), following
	}
	return parsed, nil
}

func nextStep(rest, written string) (next step, following string, err error) {
	switch rest[0] {
	case '.':
		rest = rest[1:]
		end := strings.IndexAny(rest, ".[")
		if end < 0 {
			end = len(rest)
		}
		if key := rest[:end]; key == "" || strings.Contains(key, "]") {
			return next, "", errors.New("invalid segment in " + written)
		}
		return step{key: rest[:end]}, rest[end:], nil
	case '[':
		inner, following, closed := strings.Cut(rest[1:], "]")
		if !closed {
			return next, "", errors.New("unclosed [ in " + written)
		}
		next, err := bracketed(strings.TrimSpace(inner), written)
		return next, following, err
	}
	return next, "", errors.New("unexpected character in " + written)
}

func bracketed(inner, written string) (step, error) {
	for _, quote := range []string{`"`, "'"} {
		key, opened := strings.CutPrefix(inner, quote)
		if key, closed := strings.CutSuffix(key, quote); opened && closed {
			if key == "" {
				return step{}, errors.New("empty key in " + written)
			}
			return step{key: key}, nil
		}
	}
	index, err := strconv.ParseUint(strings.TrimPrefix(inner, "+"), 10, 63)
	if err != nil {
		return step{}, fmt.Errorf("invalid index [%s] in %s", inner, written)
	}
	return step{index: int(index), item: true}, nil
}

func (p path) problem(position int) string {
	switch {
	case len(p) > 0 && p[0].key == "payload":
		return ""
	case len(p) == 0 || p[0].key != "actions":
		return "must start with $.payload or $.actions[n]"
	case len(p) < 2 || !p[1].item || p[1].index >= position:
		return "must reference an earlier action as $.actions[n]"
	}
	return ""
}

func (p path) lookup(content any) (any, bool) {
	for _, next := range p {
		if next.item {
			items, _ := content.([]any)
			if next.index >= len(items) {
				return nil, false
			}
			content = items[next.index]
			continue
		}
		members, _ := content.(map[string]any)
		member, found := members[next.key]
		if !found {
			return nil, false
		}
		content = member
	}
	return content, true
}

type part struct {
	text string
	path path
}

type expression struct {
	constant any
	path     path
	parts    []part
}

func parseExpression(value any) (*expression, error) {
	switch written := value.(type) {
	case []any, map[string]any:
		return nil, errors.New("must be a $.path, a text template or a scalar constant")
	case string:
		trimmed := strings.TrimSpace(written)
		if strings.HasPrefix(trimmed, "$") && !strings.ContainsFunc(trimmed, unicode.IsSpace) {
			parsed, err := parsePath(trimmed)
			return &expression{path: append(path{}, parsed...)}, err
		}
		if strings.Contains(written, opening) {
			parts, err := parseTemplate(written)
			return &expression{parts: parts}, err
		}
	}
	return &expression{constant: value}, nil
}

func parseTemplate(written string) (parts []part, err error) {
	for {
		before, after, found := strings.Cut(written, opening)
		if before != "" {
			parts = append(parts, part{text: before})
		}
		if !found {
			return parts, nil
		}
		inner, rest, closed := strings.Cut(after, closing)
		if !closed {
			return nil, errors.New("unclosed {{ in template")
		}
		parsed, err := parsePath(inner)
		if err != nil {
			return nil, err
		}
		parts, written = append(parts, part{path: append(path{}, parsed...)}), rest
	}
}

func (e *expression) paths() []path {
	if e.path != nil {
		return []path{e.path}
	}
	var found []path
	for _, item := range e.parts {
		if item.path != nil {
			found = append(found, item.path)
		}
	}
	return found
}

func (e *expression) evaluate(content any) (any, bool) {
	switch {
	case e.path != nil:
		return e.path.lookup(content)
	case e.parts == nil:
		return e.constant, true
	}
	var rendered strings.Builder
	for _, item := range e.parts {
		if item.path == nil {
			rendered.WriteString(item.text)
		} else if value, found := item.path.lookup(content); found {
			shown, _ := scalarText(value)
			rendered.WriteString(shown)
		}
	}
	return strings.TrimSpace(rendered.String()), true
}

func scalarText(value any) (string, bool) {
	switch value := value.(type) {
	case nil, map[string]any:
		return "", false
	case string:
		return value, true
	case []any:
		var texts []string
		for _, item := range value {
			if shown, known := scalarText(item); known {
				texts = append(texts, shown)
			}
		}
		return strings.Join(texts, ", "), len(texts) > 0
	}
	written, err := json.Marshal(value)
	return string(written), err == nil
}
