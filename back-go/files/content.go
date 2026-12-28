package files

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/fault"
)

const (
	longestName      = 200
	longestExtension = 16
	sniffed          = 1024
	defaultName      = "file"
	byteOrderMark    = '\uFEFF'

	typeText = "text/plain"
	typeCSV  = "text/csv"
	typeXML  = "application/xml"

	typeHTML    = "text/html"
	typeMarkup  = "text/markup"
	typeUnknown = "application/octet-stream"
)

func detect(content []byte, name string) string {
	text := string(content)
	for _, known := range signatures {
		if known.found(text) {
			return known.kind
		}
	}
	if strings.Contains(text, "\x00") || !utf8.ValidString(text) || markup(text) {
		return refused
	}
	if strings.EqualFold(extension(name), "csv") {
		return typeCSV
	}
	return typeText
}

func markup(text string) bool {
	head := strings.ToValidUTF8(text[:min(len(text), sniffed)], "")
	return strings.HasPrefix(strings.TrimLeftFunc(head, func(letter rune) bool { return letter == byteOrderMark || unicode.IsSpace(letter) }), "<")
}

func dataXML(content []byte, name string) bool {
	text := string(content)
	if !strings.EqualFold(extension(name), "xml") || !utf8.ValidString(text) || strings.Contains(text, "<?xml-stylesheet") {
		return false
	}
	reader := xml.NewDecoder(strings.NewReader(strings.TrimLeft(text, string(byteOrderMark))))
	reader.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	depth, roots := 0, 0
	for {
		token, err := reader.Token()
		if errors.Is(err, io.EOF) {
			return roots == 1
		}
		if err != nil {
			return false
		}
		switch token := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
			}
			depth++
			if active(token.Name) {
				return false
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(token)) != "" {
				return false
			}
		case xml.Directive:
			return false
		}
	}
}

func active(name xml.Name) bool {
	return slices.Contains([]string{"html", "svg", "script"}, strings.ToLower(name.Local)) ||
		name.Space == "http://www.w3.org/1999/xhtml" || name.Space == "http://www.w3.org/2000/svg"
}

func tidyName(written string) string {
	base := written[strings.LastIndexAny(written, `/\`)+1:]
	base = strings.Map(func(letter rune) rune {
		if unicode.IsControl(letter) || redirects(letter) {
			return -1
		}
		return letter
	}, base)
	base = strings.TrimSpace(strings.TrimRight(strings.TrimLeft(strings.TrimSpace(base), "."), ". "))
	if base == "" {
		return defaultName
	}
	return shortened(base)
}

func redirects(letter rune) bool {
	return letter == '\u200e' || letter == '\u200f' || letter >= '\u202a' && letter <= '\u202e' || letter >= '\u2066' && letter <= '\u2069'
}

func shortened(name string) string {
	letters := []rune(name)
	if len(letters) <= longestName {
		return name
	}
	ending := []rune(extension(name))
	if len(ending) == 0 || len(ending) > longestExtension {
		return string(letters[:longestName])
	}
	stem := string(letters[:longestName-len(ending)-1])
	return strings.TrimRightFunc(stem, unicode.IsSpace) + "." + string(ending)
}

func extension(name string) string {
	at := strings.LastIndexByte(name, '.')
	if at < 0 {
		return ""
	}
	return name[at+1:]
}

func Allowed(content []byte, name string) (string, error) {
	if kind := detect(content, name); kind != refused {
		return kind, nil
	}
	return "", fault.New(fault.Validation, CodeTypeNotAllowed, "this file type is not allowed")
}

func KindOf(content []byte, name string) string {
	switch kind := detect(content, name); {
	case strings.EqualFold(extension(name), "xml"):
		return typeXML
	case kind != refused:
		return kind
	case page(string(content)):
		return typeHTML
	case utf8.Valid(content) && markup(string(content)):
		return typeMarkup
	}
	return typeUnknown
}

func page(text string) bool {
	head := strings.ToLower(strings.TrimSpace(text[:min(len(text), sniffed)]))
	return strings.HasPrefix(head, "<!doctype html") || strings.HasPrefix(head, "<html")
}
