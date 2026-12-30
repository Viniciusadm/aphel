package organization

import (
	"slices"
	"strconv"
	"strings"
)

const (
	ReservedPrefix = "/_aphel"
	RecoveryPath   = "/_aphel/app"

	longestHost    = 253
	longestSegment = 40
	root           = "/"
)

var reservedSegments = []string{"api", "_aphel", ".well-known"}

type Mounts struct {
	App  AppMount  `json:"app"`
	Site SiteMount `json:"site"`
}

type AppMount struct {
	BasePath string `json:"base_path"`
}

type SiteMount struct {
	BasePath      string   `json:"base_path"`
	Host          *string  `json:"host"`
	RedirectHosts []string `json:"redirect_hosts"`
}

func prefixOf(path string) string { return strings.TrimRight(path, "/") }

func (s SiteMount) Prefix() string { return prefixOf(s.BasePath) }

func (m Mounts) Equal(other Mounts) bool {
	return m.App == other.App && m.Site.BasePath == other.Site.BasePath && equal(m.Site.Host, other.Site.Host) &&
		slices.Equal(m.Site.RedirectHosts, other.Site.RedirectHosts)
}

func equal(left, right *string) bool {
	return left == right || left != nil && right != nil && *left == *right
}

func alphanumeric(text string) bool {
	return text != "" && !strings.ContainsFunc(text, func(letter rune) bool {
		return (letter < 'a' || letter > 'z') && (letter < '0' || letter > '9') && letter != '-'
	}) && !strings.HasPrefix(text, "-") && !strings.HasSuffix(text, "-")
}

func tidyHost(written string) (string, bool) {
	host := strings.ToLower(strings.TrimRight(strings.TrimSpace(written), "/"))
	bare, secure := strings.CutPrefix(host, "https://")
	if !secure {
		bare = strings.TrimPrefix(host, "http://")
	}
	name, port := bare, ""
	at := strings.LastIndexByte(bare, ':')
	if at >= 0 {
		name, port = bare[:at], bare[at+1:]
	}
	if len(bare) > longestHost {
		return "", false
	}
	for label := range strings.SplitSeq(name, ".") {
		if !alphanumeric(label) {
			return "", false
		}
	}
	number, err := strconv.ParseUint(strings.TrimPrefix(port, "+"), 10, 16)
	return bare, at < 0 || err == nil && number > 0
}

func tidyPath(written string) (string, bool) {
	segment := strings.ToLower(strings.Trim(strings.TrimSpace(written), "/"))
	if segment == "" {
		return root, true
	}
	return root + segment, len(segment) <= longestSegment && !slices.Contains(reservedSegments, segment) && alphanumeric(segment)
}

func tidyBaseURL(written string) (string, bool) {
	address := strings.TrimRight(strings.TrimSpace(written), "/")
	rest, ok := strings.CutPrefix(address, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(address, "http://")
	}
	host, _, _ := strings.Cut(rest, "/")
	return address, ok && host != "" && !strings.ContainsAny(rest, `?#@\`) && !spaced(rest)
}

func tidied(written string, tidy func(string) (string, bool)) string {
	if clean, ok := tidy(written); ok {
		return clean
	}
	return strings.TrimSpace(written)
}

func is(written string, tidy func(string) (string, bool)) bool {
	clean, ok := tidy(written)
	return ok && clean == written
}

func TidyHost(written string) string { return tidied(written, tidyHost) }

func TidyPath(written string) string { return tidied(written, tidyPath) }

func ParseBaseURL(written string) (string, bool) { return tidyBaseURL(written) }

func TidyBaseURL(written string) string { return tidied(written, tidyBaseURL) }
