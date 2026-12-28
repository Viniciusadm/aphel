package blocks

import (
	"regexp"
	"slices"
	"strings"
)

var (
	addressShape = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	reserved     = []string{"account", "api", "book", "conta", "de", "en", "es", "fr", "it", "p", "pt", "pt-br", "quote", "robots", "sitemap"}
)

func CheckSlug(written string) (string, error) {
	slug := strings.ToLower(strings.Trim(strings.TrimSpace(written), "/"))
	if len(slug) > 80 || !addressShape.MatchString(slug) {
		return "", &Problem{"slug_invalid", "slug", "the address uses lowercase letters, digits and hyphens, such as about-us"}
	}
	if slices.Contains(reserved, slug) {
		return "", &Problem{"slug_reserved", "slug", "/" + slug + " is used by the system; choose another address"}
	}
	return slug, nil
}
