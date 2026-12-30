package sitepack

import (
	"encoding/hex"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const mostSegments = 8

type segment struct {
	text      string
	parameter bool
}

type Path struct{ segments []segment }

var (
	identifier = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
	literal    = regexp.MustCompile(`^[a-z0-9.-][a-z0-9_.-]*$`)
)

func ParsePath(written string) (Path, error) {
	rest, rooted := strings.CutPrefix(written, "/")
	if !rooted {
		return Path{}, fmt.Errorf("%s: must start with /", written)
	}
	var path Path
	if rest = strings.TrimRight(rest, "/"); rest != "" {
		for part := range strings.SplitSeq(rest, "/") {
			inner, opened := strings.CutPrefix(part, "{")
			name, closed := strings.CutSuffix(inner, "}")
			switch {
			case opened && closed && identifier.MatchString(name):
				path.segments = append(path.segments, segment{name, true})
			case opened && closed:
				return Path{}, fmt.Errorf("%s: parameters look like {slug} (lowercase letters, digits, _)", written)
			case literal.MatchString(part):
				path.segments = append(path.segments, segment{part, false})
			default:
				return Path{}, fmt.Errorf("%s: segments use lowercase letters, digits, - _ . and cannot start with _", written)
			}
		}
	}
	if len(path.segments) > mostSegments {
		return Path{}, fmt.Errorf("%s: at most %d segments", written, mostSegments)
	}
	parameters := path.Parameters()
	slices.Sort(parameters)
	if len(slices.Compact(parameters)) != len(path.Parameters()) {
		return Path{}, fmt.Errorf("%s: repeats a parameter", written)
	}
	return path, nil
}

func (p Path) Parameters() []string {
	var names []string
	for _, part := range p.segments {
		if part.parameter {
			names = append(names, part.text)
		}
	}
	return names
}

func (p Path) Shape() string {
	return p.join(func(segment) string { return "{}" })
}

func (p Path) join(name func(segment) string) string {
	parts := make([]string, len(p.segments))
	for index, part := range p.segments {
		if parts[index] = part.text; part.parameter {
			parts[index] = name(part)
		}
	}
	return "/" + strings.Join(parts, "/")
}

func (p Path) MoreSpecific(other Path) int {
	weight := func(part segment) int {
		if part.parameter {
			return 1
		}
		return 2
	}
	return slices.CompareFunc(p.segments, other.segments, func(left, right segment) int { return weight(left) - weight(right) })
}

func (p Path) Match(path string) (map[string]string, bool) {
	rest, rooted := strings.CutPrefix(path, "/")
	if !rooted {
		return nil, false
	}
	var parts []string
	if rest = strings.TrimRight(rest, "/"); rest != "" {
		parts = strings.Split(rest, "/")
	}
	if len(parts) != len(p.segments) {
		return nil, false
	}
	found := map[string]string{}
	for index, part := range p.segments {
		switch {
		case part.parameter && parts[index] != "":
			found[part.text] = parts[index]
		case part.parameter, part.text != parts[index]:
			return nil, false
		}
	}
	return found, true
}

func (p Path) Build(values map[string]string) (string, bool) {
	for _, name := range p.Parameters() {
		if values[name] == "" {
			return "", false
		}
	}
	return p.join(func(part segment) string { return Encode(values[part.text]) }), true
}

func Encode(value string) string { return strings.ReplaceAll(url.QueryEscape(value), "+", "%20") }

var escaped = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)

func Decode(value string) string {
	decoded := escaped.ReplaceAllStringFunc(value, func(found string) string {
		letter, _ := hex.DecodeString(found[1:])
		return string(letter)
	})
	return strings.ToValidUTF8(decoded, "\uFFFD")
}

func sorted[V any](values map[string]V) []string { return slices.Sorted(maps.Keys(values)) }
