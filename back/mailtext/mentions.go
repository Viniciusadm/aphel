package mailtext

import (
	"regexp"
	"slices"
	"strings"
)

var mention = regexp.MustCompile(`@\[([^\[\]\n]{1,200})\]\(user:([0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12})\)`)

func Mentions(body string) []string {
	var ids []string
	for _, found := range mention.FindAllStringSubmatch(body, -1) {
		if id := strings.ToLower(found[2]); !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func MentionsAsText(body string) string { return mention.ReplaceAllString(body, "@$1") }
