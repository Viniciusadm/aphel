package knowledge

import (
	"strings"
	"unicode/utf8"
)

const chunkSize = 1200

func pack(pieces []string, separator string) []string {
	var packed []string
	var current strings.Builder
	size := 0
	for _, piece := range pieces {
		length := utf8.RuneCountInString(piece)
		if size > 0 && size+length+len(separator) > chunkSize {
			packed = append(packed, current.String())
			current.Reset()
			size = 0
		}
		if size > 0 {
			current.WriteString(separator)
			size += len(separator)
		}
		current.WriteString(piece)
		size += length
	}
	if size > 0 {
		packed = append(packed, current.String())
	}
	return packed
}

func (c content) chunks() []string {
	var pieces []string
	for paragraph := range strings.SplitSeq(c.body, "\n\n") {
		paragraph = strings.TrimSpace(paragraph)
		switch {
		case paragraph == "":
		case utf8.RuneCountInString(paragraph) > chunkSize:
			pieces = append(pieces, pack(strings.Fields(paragraph), " ")...)
		default:
			pieces = append(pieces, paragraph)
		}
	}
	groups := pack(pieces, "\n\n")
	title, summary := strings.TrimSpace(c.title), strings.TrimSpace(c.summary)
	if len(groups) == 0 && summary != "" {
		groups = []string{""}
	}
	for index, group := range groups {
		parts := []string{title}
		if index == 0 && summary != "" {
			parts = append(parts, summary)
		}
		if group != "" {
			parts = append(parts, group)
		}
		groups[index] = strings.Join(parts, "\n\n")
	}
	return groups
}
