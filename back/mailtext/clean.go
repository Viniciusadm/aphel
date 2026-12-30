package mailtext

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	ExcerptLength = 280
	PreviewLength = 160

	longestMessageID = 250
	longestAddress   = 320
)

func Truncate(written string, most int) string {
	if utf8.RuneCountInString(written) <= most {
		return written
	}
	return string([]rune(written)[:max(most-1, 0)]) + "…"
}

func SingleLine(written string, most int) string {
	return Truncate(strings.Join(strings.Fields(written), " "), most)
}

var lineEnds = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func Clean(body string) string {
	return strings.TrimSpace(strings.Map(func(letter rune) rune {
		if unicode.IsControl(letter) && letter != '\n' && letter != '\t' {
			return -1
		}
		return letter
	}, lineEnds.Replace(body)))
}

func Phone(raw string) string {
	digits := 0
	number := strings.Map(func(letter rune) rune {
		if letter >= '0' && letter <= '9' {
			digits++
			return letter
		}
		if strings.ContainsRune(" +-().", letter) {
			return -1
		}
		return 'x'
	}, strings.TrimSpace(raw))
	if strings.Contains(number, "x") || digits < 8 || digits > 15 || number[0] == '0' {
		return ""
	}
	return "+" + number
}

func unbracketed(raw string) string {
	return strings.TrimRight(strings.TrimLeft(strings.TrimSpace(raw), "<"), ">")
}

func Email(raw string) string {
	address := strings.ToLower(unbracketed(raw))
	local, domain, found := strings.Cut(address, "@")
	switch {
	case !found, local == "", !strings.Contains(domain, "."), strings.HasPrefix(domain, "."), strings.HasSuffix(domain, "."), len(address) > longestAddress:
		return ""
	case strings.ContainsFunc(address, func(letter rune) bool {
		return unicode.IsSpace(letter) || unicode.IsControl(letter) || strings.ContainsRune(`<>,;"`, letter)
	}):
		return ""
	}
	return address
}

func MessageID(raw string) string {
	id := strings.TrimSpace(unbracketed(raw))
	if len(id) > longestMessageID || strings.ContainsFunc(id, unicode.IsSpace) {
		return ""
	}
	return id
}

func SplitName(name string) (first string, last *string) {
	name = strings.TrimSpace(name)
	at := strings.IndexFunc(name, unicode.IsSpace)
	if at < 0 {
		return name, nil
	}
	if rest := strings.TrimSpace(name[at:]); rest != "" {
		last = &rest
	}
	return name[:at], last
}

var htmlEscapes = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

func Escape(written string) string { return htmlEscapes.Replace(written) }
