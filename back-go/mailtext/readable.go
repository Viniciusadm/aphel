package mailtext

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	longURL      = 100
	shortestText = 20
	mostIndent   = 6
	joiner       = '\u200d'
	firstSymbol  = '\u2190'
)

var (
	talkMarks  = []string{"forwarded message", "mensagem encaminhada", "mensaje reenviado"}
	htmlTags   = []string{"</p>", "<br", "</div>", "</span>", "<html", "</td>", "</a>"}
	unseenMark = []rune{'\u00ad', '\u034f', '\u061c', '\u180e', '\u200b', '\u200c', '\u200e', '\u200f', '\u2060', '\ufeff'}

	imageMarks  = regexp.MustCompile(`(?i)\[(?:image|imagem|cid)\s*:[^\]\n]*\]|\[[^\]\n]*Description automatically generated[^\]\n]*\]`)
	mailtoMarks = regexp.MustCompile(`(?i)\s?<mailto:[^>\s]*>`)
	wrappedURLs = regexp.MustCompile(`(?i)(\S*)([ \t\n]?)[<\[(][ \t]*(https?://[^\s>\])]+)[ \t]*[>\])]`)
)

type Readable struct {
	Text     string
	Designed bool
}

func looksLikeHTML(body string) bool {
	lowered, found := strings.ToLower(body), 0
	for _, tag := range htmlTags {
		if strings.Contains(lowered, tag) {
			found++
		}
	}
	return found >= 2
}

func partOfTalk(text string) bool {
	_, quoted := QuoteLine(text)
	return quoted || anyOf(talkMarks, strings.Contains, strings.ToLower(text))
}

func designed(html, text string, bulk bool) bool {
	lowered := strings.ToLower(html)
	tables := strings.Count(lowered, "<table")
	if tables == 0 || partOfTalk(text) {
		return false
	}
	return bulk || !strings.Contains(lowered, "msonormal") && (tables >= 2 || strings.Contains(lowered, "<style"))
}

func plainLetters(text string) string {
	var plain strings.Builder
	var last rune
	for _, letter := range text {
		switch {
		case letter == joiner:
			if last < firstSymbol {
				continue
			}
		case letter == '\u2028' || letter == '\u2029':
			letter = '\n'
		case slices.Contains(unseenMark, letter):
			continue
		case letter != '\n' && unicode.IsSpace(letter):
			letter = ' '
		}
		plain.WriteRune(letter)
		last = letter
	}
	return plain.String()
}

func trimPrefixes(written, prefix string) string {
	for strings.HasPrefix(written, prefix) {
		written = written[len(prefix):]
	}
	return written
}

func bareAddress(written string) string {
	written = strings.ToLower(written)
	for _, prefix := range []string{"https://", "http://", "www."} {
		written = trimPrefixes(written, prefix)
	}
	return strings.TrimFunc(written, func(letter rune) bool { return !unicode.IsLetter(letter) && !unicode.IsNumber(letter) })
}

func sameAddress(label, url string) bool {
	label = bareAddress(label)
	return strings.Contains(label, ".") && label == bareAddress(url)
}

func withoutLinkMarks(text string, designed bool) string {
	var plain strings.Builder
	from := 0
	for _, at := range wrappedURLs.FindAllStringSubmatchIndex(text, -1) {
		label, url := text[at[2]:at[3]], text[at[6]:at[7]]
		plain.WriteString(text[from:at[0]])
		if sameAddress(label, url) || designed && utf8.RuneCountInString(url) >= longURL {
			plain.WriteString(label)
		} else {
			plain.WriteString(text[at[0]:at[1]])
		}
		from = at[1]
	}
	plain.WriteString(text[from:])
	return plain.String()
}

func tidy(text string, designed bool) string {
	text = plainLetters(DecodeEntities(text))
	text = mailtoMarks.ReplaceAllLiteralString(imageMarks.ReplaceAllLiteralString(text, ""), "")
	return joinLines(withoutLinkMarks(text, designed), func(indent int, words string) string {
		return strings.Repeat(" ", min(indent, mostIndent)) + words
	})
}

func Read(text, html string, bulk bool) Readable {
	hasHTML := strings.TrimSpace(html) != ""
	fromHTML := ""
	if hasHTML {
		fromHTML = FromHTML(html)
	}
	plain := fromHTML
	if strings.TrimSpace(text) != "" {
		switch {
		case !looksLikeHTML(text):
			plain = text
		case !hasHTML:
			plain = FromHTML(text)
		}
	}
	drawn := hasHTML && designed(html, plain, bulk)
	if drawn && utf8.RuneCountInString(strings.TrimSpace(fromHTML)) >= shortestText {
		plain = fromHTML
	}
	return Readable{tidy(plain, drawn), drawn}
}
