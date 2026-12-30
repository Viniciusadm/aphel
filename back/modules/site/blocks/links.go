package blocks

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	longestAnchor = 41
	longestLink   = 500
	longestEmbed  = 120
)

var (
	anchorShape = regexp.MustCompile(`^#[A-Za-z0-9-]+$`)
	tokenShape  = regexp.MustCompile(`^[A-Za-z0-9_-]+`)
	digitsShape = regexp.MustCompile(`^[0-9]+`)
	schemes     = []string{"https://", "http://", "mailto:", "tel:"}
)

func IsSafeLink(link string) bool {
	if anchorShape.MatchString(link) {
		return len(link) <= longestAnchor
	}
	written := strings.ToLower(link)
	local := strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//")
	external := slices.ContainsFunc(schemes, func(scheme string) bool { return strings.HasPrefix(written, scheme) && len(written) > len(scheme) })
	return (local || external) && Length(link) <= longestLink && !strings.ContainsFunc(link, func(letter rune) bool {
		return unicode.IsSpace(letter) || unicode.IsControl(letter) || letter == '\\'
	})
}

func digitsOf(written string) string {
	return strings.Map(func(letter rune) rune {
		if letter < '0' || letter > '9' {
			return -1
		}
		return letter
	}, written)
}

func PhoneDisplay(phone string) string {
	national := digitsOf(phone)
	if strings.HasPrefix(phone, "+") {
		local, brazilian := strings.CutPrefix(national, "55")
		if !brazilian {
			return phone
		}
		national = local
	}
	switch len(national) {
	case 11:
		return "(" + national[:2] + ") " + national[2:7] + "-" + national[7:]
	case 10:
		return "(" + national[:2] + ") " + national[2:6] + "-" + national[6:]
	}
	return phone
}

type Media struct {
	Provider string
	ID       string
}

func youtube(candidate string) *Media {
	if id := tokenShape.FindString(candidate); len(id) == 11 {
		return &Media{"youtube", id}
	}
	return nil
}

func vimeo(candidate string) *Media {
	if id := digitsShape.FindString(candidate); id != "" && len(id) <= 12 {
		return &Media{"vimeo", id}
	}
	return nil
}

func cutAny(written string, prefixes ...string) (string, bool) {
	for _, prefix := range prefixes {
		if rest, found := strings.CutPrefix(written, prefix); found {
			return rest, true
		}
	}
	return written, false
}

func VideoOf(address string) *Media {
	rest, web := cutAny(strings.TrimSpace(address), "https://", "http://")
	if !web {
		return nil
	}
	rest = strings.TrimPrefix(strings.TrimPrefix(rest, "www."), "m.")
	if path, short := strings.CutPrefix(rest, "youtu.be/"); short {
		return youtube(path)
	}
	if path, full := cutAny(rest, "youtube.com/", "youtube-nocookie.com/"); full {
		if query, watching := strings.CutPrefix(path, "watch?"); watching {
			for pair := range strings.SplitSeq(query, "&") {
				if id, found := strings.CutPrefix(pair, "v="); found {
					return youtube(id)
				}
			}
			return nil
		}
		if id, found := cutAny(path, "shorts/", "embed/", "live/"); found {
			return youtube(id)
		}
		return nil
	}
	if path, found := cutAny(rest, "player.vimeo.com/video/", "vimeo.com/"); found {
		return vimeo(path)
	}
	return nil
}

func embedded(provider, candidate string) *Media {
	if id := tokenShape.FindString(candidate); id != "" && len(id) <= longestEmbed {
		return &Media{provider, id}
	}
	return nil
}

func EmbedOf(address string) *Media {
	rest, secure := strings.CutPrefix(strings.TrimSpace(address), "https://")
	host, path, found := strings.Cut(strings.TrimPrefix(rest, "www."), "/")
	if !secure || !found {
		return nil
	}
	if end := strings.IndexAny(path, "?#"); end >= 0 {
		path = path[:end]
	}
	segments := slices.DeleteFunc(strings.Split(path, "/"), func(segment string) bool { return segment == "" })
	if len(segments) == 0 {
		return nil
	}
	first := segments[0]
	switch {
	case host == "docs.google.com":
		if len(segments) >= 4 && slices.Equal(segments[:3], []string{"forms", "d", "e"}) {
			return embedded("google_forms", segments[3])
		}
	case host == "form.typeform.com" || strings.HasSuffix(host, ".typeform.com"):
		if len(segments) >= 2 && first == "to" {
			return embedded("typeform", segments[1])
		}
	case host == "tally.so":
		if len(segments) >= 2 && (first == "r" || first == "embed") {
			return embedded("tally", segments[1])
		}
	case host == "form.jotform.com" || host == "jotform.com":
		if only(first, digit) {
			return embedded("jotform", first)
		}
	case host == "calendly.com":
		user := embedded("calendly", first)
		if user == nil || len(segments) == 1 {
			return user
		}
		if event := embedded("calendly", segments[1]); event != nil {
			return &Media{"calendly", user.ID + "/" + event.ID}
		}
	}
	return nil
}
