package search

import (
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/text"
)

const (
	shortestQuery   = 2
	longestQuery    = 100
	shortestWord    = 2
	mostWords       = 8
	longestValue    = 1000
	longestContent  = 4000
	fewestDigits    = 6
	mostDigits      = 15
	phoneCharacters = "0123456789 +()-./"
)

func digitsOf(written string) string {
	return strings.Map(func(letter rune) rune {
		if letter >= '0' && letter <= '9' {
			return letter
		}
		return -1
	}, written)
}

func phoneLike(written string) bool {
	digits := len(digitsOf(written))
	return strings.Trim(written, phoneCharacters) == "" && digits >= fewestDigits && digits <= mostDigits
}

func searchable(written string) string {
	content := text.NormalizeName(written)
	if phoneLike(strings.TrimSpace(written)) {
		if digits := digitsOf(written); digits != content {
			content += " " + digits
		}
	}
	return text.Cut(content, longestContent)
}

func wordsOf(query string) ([]string, error) {
	if length := utf8.RuneCountInString(query); length < shortestQuery || length > longestQuery {
		return nil, fault.Field(invalidSearch, "q", "must have between 2 and 100 characters")
	}
	if phoneLike(query) {
		return []string{digitsOf(query)}, nil
	}
	var words []string
	for _, word := range strings.Fields(text.NormalizeName(query)) {
		if utf8.RuneCountInString(word) >= shortestWord && !slices.Contains(words, word) {
			words = append(words, word)
		}
	}
	return words[:min(len(words), mostWords)], nil
}
