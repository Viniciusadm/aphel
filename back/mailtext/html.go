package mailtext

import (
	"html"
	"regexp"
	"strings"
)

func blocks(tags ...string) []*regexp.Regexp {
	patterns := make([]*regexp.Regexp, len(tags))
	for index, tag := range tags {
		patterns[index] = regexp.MustCompile(`(?is)<` + tag + `\b[^>]*>.*?</\s*` + tag + `\s*>`)
	}
	return patterns
}

func unseen(tags ...string) []*regexp.Regexp {
	patterns := make([]*regexp.Regexp, len(tags))
	for index, tag := range tags {
		patterns[index] = regexp.MustCompile(`(?is)<` + tag + `\b[^>]*\bstyle\s*=\s*["'][^"'>]*display\s*:\s*none[^>]*>.*?</\s*` + tag + `\s*>`)
	}
	return patterns
}

var (
	dangerousBlocks = blocks("script", "iframe", "object", "applet", "form", "frameset")
	hiddenBlocks    = blocks("style", "head", "title", "script")
	unseenBlocks    = unseen("div", "span", "p", "td")

	dangerousTags   = regexp.MustCompile(`(?is)</?\s*(script|iframe|object|embed|applet|form|frameset|frame|base|meta|link)\b[^>]*>`)
	eventAttributes = regexp.MustCompile(`(?is)\s+on[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	scriptURLs      = regexp.MustCompile(`(?is)\b(href|src|action|formaction|background|xlink:href)\s*=\s*("\s*(?:javascript|vbscript|data:text/html)[^"]*"|'\s*(?:javascript|vbscript|data:text/html)[^']*'|(?:javascript|vbscript):[^\s>]*)`)
	comments        = regexp.MustCompile(`(?s)<!--.*?-->`)
	sourceSpaces    = regexp.MustCompile(`[ \t\r\n]+`)
	lineBreaks      = regexp.MustCompile(`(?i)<br\b[^>]*>`)
	paragraphEnds   = regexp.MustCompile(`(?i)</\s*(p|h[1-6])\s*>`)
	blockEdges      = regexp.MustCompile(`(?i)</?\s*(p|div|li|tr|h[1-6]|blockquote|table|ul|ol|hr|section|article|header|footer)\b[^>]*>`)
	edgeRuns        = regexp.MustCompile(` *\x01[ \x01]*`)
	cellEnds        = regexp.MustCompile(`(?i)</\s*(td|th)\s*>`)
	listItems       = regexp.MustCompile(`(?i)<li\b[^>]*>`)
	anyTag          = regexp.MustCompile(`(?s)</?[A-Za-z!?][^>]*>`)
	entities        = regexp.MustCompile(`&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)
)

func without(written string, patterns []*regexp.Regexp) string {
	for _, pattern := range patterns {
		written = pattern.ReplaceAllLiteralString(written, "")
	}
	return written
}

func DecodeEntities(written string) string {
	if !strings.Contains(written, "&") {
		return written
	}
	return entities.ReplaceAllStringFunc(written, func(entity string) string {
		switch decoded := html.UnescapeString(entity); decoded {
		case "\u00a0", "\x00":
			return " "
		default:
			return decoded
		}
	})
}

func Sanitize(written string) string {
	written = without(written, dangerousBlocks)
	written = dangerousTags.ReplaceAllLiteralString(written, "")
	written = eventAttributes.ReplaceAllLiteralString(written, "")
	return scriptURLs.ReplaceAllString(written, `${1}="#"`)
}

func FromHTML(written string) string {
	text := without(without(comments.ReplaceAllLiteralString(written, ""), hiddenBlocks), unseenBlocks)
	if !strings.Contains(strings.ToLower(text), "<pre") {
		text = sourceSpaces.ReplaceAllLiteralString(text, " ")
	}
	for _, step := range []struct {
		pattern     *regexp.Regexp
		replacement string
	}{
		{lineBreaks, "\n"}, {paragraphEnds, "\x01\n"}, {listItems, "\x01- "}, {blockEdges, "\x01"}, {cellEnds, " "}, {anyTag, ""}, {edgeRuns, "\n"},
	} {
		text = step.pattern.ReplaceAllLiteralString(text, step.replacement)
	}
	return joinLines(DecodeEntities(text), func(_ int, words string) string { return words })
}

func joinLines(text string, compose func(indent int, words string) string) string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		words := strings.Join(strings.Fields(line), " ")
		if words == "" {
			if len(lines) > 0 && lines[len(lines)-1] != "" {
				lines = append(lines, "")
			}
			continue
		}
		lines = append(lines, compose(len(line)-len(strings.TrimLeft(line, " \t")), words))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}
