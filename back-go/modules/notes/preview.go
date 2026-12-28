package notes

import (
	"strings"

	"aphel/mailtext"
	"aphel/text"
)

const longestPreview = 140

var decorations = strings.NewReplacer("*", "", "`", "", "~", "")

func preview(body string) string {
	for line := range strings.SplitSeq(mailtext.MentionsAsText(body), "\n") {
		if line = withoutMarkers(line); line != "" {
			return text.Truncate(strings.TrimSpace(decorations.Replace(line)), longestPreview)
		}
	}
	return ""
}

func withoutMarkers(line string) string {
	line = strings.TrimSpace(line)
	for {
		rest := line
		for _, marker := range []string{"#", ">", "- ", "* ", "+ "} {
			if trimmed, found := strings.CutPrefix(line, marker); found {
				rest = strings.TrimLeft(trimmed, " \t")
				break
			}
		}
		if rest == line {
			return strings.TrimSpace(line)
		}
		line = rest
	}
}
