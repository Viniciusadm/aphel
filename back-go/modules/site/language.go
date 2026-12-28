package site

import (
	"net/http"
	"net/url"
	"strings"

	"aphel/organization"
)

type language struct {
	mount     string
	code      string
	available []string
}

func languageAt(mount, path string, available []string) (language, string) {
	found := language{mount: mount, available: available}
	first, rest := firstSegment(path)
	for _, code := range available {
		if first != "" && languageSlug(code) == first {
			found.code = code
			if rest == "" {
				rest = "/"
			}
			return found, rest
		}
	}
	return found, path
}

func firstSegment(path string) (first, rest string) {
	trimmed := strings.TrimLeft(path, "/")
	first, _, _ = strings.Cut(trimmed, "/")
	return first, trimmed[len(first):]
}

func (l *language) prefix() string {
	if l.code == "" {
		return l.mount
	}
	return l.mount + "/" + languageSlug(l.code)
}

func (l *language) locale(profile *organization.Profile) string {
	if l.code == "" && profile != nil {
		return profile.Locale
	}
	return l.code
}

func (l *language) alternates(usual, locale, origin, current string) []any {
	shown := []any{}
	add := func(code, base string) {
		shown = append(shown, object{"code": code, "url": origin + base + current, "path": base + current, "current": code == locale})
	}
	if len(l.available) == 0 {
		return shown
	}
	add(usual, l.mount)
	for _, code := range l.available {
		if code != usual {
			add(code, l.mount+"/"+languageSlug(code))
		}
	}
	return shown
}

func originOf(address string) string {
	start := strings.Index(address, "://")
	if start >= 0 {
		start += len("://")
	} else {
		start = 0
	}
	if slash := strings.IndexByte(address[start:], '/'); slash >= 0 {
		return address[:start+slash]
	}
	return address
}

func absoluteURL(base, address string) string {
	switch {
	case strings.HasPrefix(address, "http://"), strings.HasPrefix(address, "https://"):
		return address
	case strings.HasPrefix(address, "/"):
		return originOf(base) + address
	}
	return base + "/" + address
}

func decodedSegment(segment string) string {
	if decoded, err := url.PathUnescape(segment); err == nil {
		return strings.ToValidUTF8(decoded, "\uFFFD")
	}
	return segment
}

func moveTo(w http.ResponseWriter, status int, location, caching string) {
	w.Header().Set("Location", location)
	w.Header().Set("Cache-Control", caching)
	w.WriteHeader(status)
}

func movedForever(w http.ResponseWriter, location string) {
	moveTo(w, http.StatusMovedPermanently, location, hourly)
}

func seeOther(w http.ResponseWriter, location string) {
	moveTo(w, http.StatusSeeOther, location, "no-store")
}

func plainText(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	w.Write([]byte(text))
}

func htmlAnswer(w http.ResponseWriter, status int, html, csp, caching string) {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Content-Security-Policy", csp)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	header.Set("Cache-Control", caching)
	w.WriteHeader(status)
	w.Write([]byte(html))
}
