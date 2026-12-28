package mailtext

import (
	"slices"
	"strings"
	"unicode"
)

const (
	headerWindow = 4
	shortestRule = 10
)

var (
	attributionStarts = []string{"em ", "on ", "le ", "am ", "el ", "il ", "op "}
	attributionEnds   = []string{"escreveu:", "wrote:", "a écrit :", "a écrit:", "schrieb:", "escribió:", "ha scritto:", "schreef:"}
	originalMarks     = []string{"original message", "mensagem original", "mensaje original", "message d'origine", "ursprüngliche nachricht"}
	forwardMarks      = []string{"forwarded message", "mensagem encaminhada", "mensaje reenviado", "message transféré", "weitergeleitete nachricht"}
	fromHeaders       = []string{"de:", "from:", "von:"}
	sentHeaders       = []string{"enviado:", "enviada em:", "enviado em:", "sent:", "date:", "data:", "gesendet:", "envoyé :", "envoyé:"}
)

func anyOf(marks []string, matches func(string, string) bool, line string) bool {
	return slices.ContainsFunc(marks, func(mark string) bool { return matches(line, mark) })
}

func attribution(line, next string) bool {
	if !anyOf(attributionStarts, strings.HasPrefix, line) {
		return false
	}
	return anyOf(attributionEnds, strings.HasSuffix, line) || anyOf(attributionEnds, strings.HasSuffix, line+" "+next)
}

func headerBlock(lines []string, index int) bool {
	return anyOf(fromHeaders, strings.HasPrefix, lines[index]) &&
		slices.ContainsFunc(lines[index+1:min(len(lines), index+1+headerWindow)], func(next string) bool { return anyOf(sentHeaders, strings.HasPrefix, next) })
}

func quoted(line string) bool { return strings.HasPrefix(line, ">") }

func quotedToEnd(lines []string, index int) bool {
	return quoted(lines[index]) && !slices.ContainsFunc(lines[index:], func(line string) bool { return line != "" && !quoted(line) })
}

func rule(line string) bool { return len(line) >= shortestRule && strings.Trim(line, "_") == "" }

func QuoteLine(body string) (start int, found bool) {
	lines := strings.Split(body, "\n")
	plain := make([]string, len(lines))
	for index, line := range lines {
		plain[index] = strings.ToLower(strings.TrimSpace(line))
	}
	start = -1
	for index, line := range plain {
		next := ""
		if index+1 < len(plain) {
			next = plain[index+1]
		}
		separator := strings.HasPrefix(line, "--") && anyOf(originalMarks, strings.Contains, line)
		if attribution(line, next) || separator || headerBlock(plain, index) || quotedToEnd(plain, index) {
			start = index
			break
		}
	}
	if start < 0 {
		return 0, false
	}
	for last := start - 1; last > 0; last-- {
		if plain[last] == "" {
			continue
		}
		if rule(plain[last]) {
			start = last
		}
		break
	}
	reply := strings.ToLower(strings.Join(lines[:start], "\n"))
	if strings.TrimSpace(reply) == "" || anyOf(forwardMarks, strings.Contains, reply) {
		return 0, false
	}
	return start, true
}

func Reply(body string) string {
	start, found := QuoteLine(body)
	if !found {
		return body
	}
	return strings.TrimRightFunc(strings.Join(strings.Split(body, "\n")[:start], "\n"), unicode.IsSpace)
}
