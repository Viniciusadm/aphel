package mailboxes

import (
	"bytes"
	"io"
	"mime"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"

	"aphel/contracts/email"
	"aphel/mailtext"
)

const mostReferences = 50

type header struct{ name, value string }

type headers []header

func (h headers) get(name string) string {
	for _, known := range h {
		if strings.EqualFold(known.name, name) {
			return known.value
		}
	}
	return ""
}

func (h headers) text(name string) string { return decodeWords(h.get(name)) }

func cutLine(raw []byte) (line, rest []byte) {
	end := bytes.IndexByte(raw, '\n')
	if end < 0 {
		return raw, nil
	}
	return bytes.TrimSuffix(raw[:end], []byte("\r")), raw[end+1:]
}

func readHeaders(raw []byte) (found headers, body []byte) {
	for len(raw) > 0 {
		var line []byte
		line, raw = cutLine(raw)
		if len(line) == 0 {
			return found, raw
		}
		if folded := line[0] == ' ' || line[0] == '\t'; folded && len(found) > 0 {
			found[len(found)-1].value += " " + strings.TrimSpace(readable(line))
			continue
		}
		name, value, named := strings.Cut(readable(line), ":")
		if named && name != "" && !strings.ContainsFunc(strings.TrimRight(name, " \t"), unicode.IsSpace) {
			found = append(found, header{strings.TrimSpace(name), strings.TrimSpace(value)})
		}
	}
	return found, nil
}

func readable(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	decoded, err := charmap.Windows1252.NewDecoder().Bytes(raw)
	if err != nil {
		return strings.ToValidUTF8(string(raw), "\ufffd")
	}
	return string(decoded)
}

func decodeCharset(raw []byte, charset string) string {
	name := strings.ToLower(strings.TrimSpace(charset))
	if name == "" || name == "utf-8" || name == "utf8" || name == "us-ascii" {
		return readable(raw)
	}
	known, err := htmlindex.Get(name)
	if err != nil {
		return readable(raw)
	}
	decoded, err := known.NewDecoder().Bytes(raw)
	if err != nil {
		return readable(raw)
	}
	return string(decoded)
}

var words = mime.WordDecoder{CharsetReader: func(charset string, input io.Reader) (io.Reader, error) {
	content, err := io.ReadAll(input)
	return strings.NewReader(decodeCharset(content, charset)), err
}}

func decodeWords(written string) string {
	if !strings.Contains(written, "=?") {
		return written
	}
	decoded, err := words.DecodeHeader(written)
	if err != nil {
		return written
	}
	return decoded
}

type content struct {
	kind       string
	parameters []header
}

func (c *content) parameter(name string) string { return headers(c.parameters).get(name) }

func (c *content) describe() string {
	text := c.kind
	for _, known := range c.parameters {
		if !strings.EqualFold(known.name, "boundary") {
			text += "; " + known.name + "=" + known.value
		}
	}
	return text
}

func parseContent(written string) *content {
	kind, rest, _ := strings.Cut(written, ";")
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		return nil
	}
	found := &content{kind: kind}
	pieces := map[string][]piece{}
	for _, written := range splitOutside(rest, ";") {
		name, value, ok := strings.Cut(written, "=")
		name, value = strings.ToLower(strings.TrimSpace(name)), unquote(strings.TrimSpace(value))
		if !ok || name == "" {
			continue
		}
		base, order, split := strings.Cut(name, "*")
		if !split {
			found.parameters = append(found.parameters, header{name, decodeWords(value)})
			continue
		}
		encoded := order == "" || strings.HasSuffix(order, "*")
		position, _ := strconv.Atoi(strings.TrimSuffix(order, "*"))
		pieces[base] = append(pieces[base], piece{position, encoded, value})
	}
	for name, known := range pieces {
		value := joinPieces(known)
		found.parameters = slices.DeleteFunc(found.parameters, func(one header) bool { return one.name == name })
		found.parameters = append(found.parameters, header{name, value})
	}
	return found
}

type piece struct {
	position int
	encoded  bool
	text     string
}

func joinPieces(pieces []piece) string {
	slices.SortStableFunc(pieces, func(left, right piece) int { return left.position - right.position })
	charset, joined := "", ""
	for index, one := range pieces {
		text := one.text
		if one.encoded {
			if index == 0 {
				if parts := strings.SplitN(text, "'", 3); len(parts) == 3 {
					charset, text = parts[0], parts[2]
				}
			}
			if decoded, err := url.PathUnescape(text); err == nil {
				text = decoded
			}
		}
		joined += text
	}
	return decodeCharset([]byte(joined), charset)
}

func unquote(text string) string {
	if len(text) < 2 || text[0] != '"' {
		return strings.TrimSuffix(text, `"`)
	}
	return strings.ReplaceAll(strings.ReplaceAll(strings.TrimSuffix(text[1:], `"`), `\"`, `"`), `\\`, `\`)
}

func splitOutside(text, separators string) []string {
	var parts []string
	quoted, escaped, angle, comment, start := false, false, false, 0, 0
	for index, letter := range text {
		switch {
		case escaped:
			escaped = false
		case letter == '\\' && (quoted || comment > 0):
			escaped = true
		case letter == '"' && comment == 0:
			quoted = !quoted
		case quoted:
		case letter == '(':
			comment++
		case letter == ')' && comment > 0:
			comment--
		case letter == '<' || letter == '>':
			angle = letter == '<'
		case comment == 0 && !angle && strings.ContainsRune(separators, letter):
			parts = append(parts, text[start:index])
			start = index + 1
		}
	}
	return append(parts, text[start:])
}

func parseAddresses(written string) []email.Address {
	found := []email.Address{}
	for _, one := range splitOutside(written, ",;") {
		if group, rest, grouped := strings.Cut(one, ":"); grouped && !strings.ContainsAny(group, `"<@`) {
			one = rest
		}
		name, address := splitAddress(strings.TrimSpace(one))
		if !strings.Contains(address, "@") {
			continue
		}
		known := email.Address{Address: strings.ToLower(address)}
		if name != "" {
			known.Name = &name
		}
		found = append(found, known)
	}
	return found
}

func splitAddress(written string) (name, address string) {
	if start := strings.LastIndex(written, "<"); start >= 0 {
		address, _, _ = strings.Cut(written[start+1:], ">")
		return strings.TrimSpace(decodeWords(unquote(strings.TrimSpace(written[:start])))), strings.TrimSpace(address)
	}
	if start := strings.Index(written, "("); start >= 0 {
		comment, _, _ := strings.Cut(written[start+1:], ")")
		return strings.TrimSpace(decodeWords(comment)), strings.TrimSpace(written[:start])
	}
	return "", written
}

func parseIDs(written string) []string {
	found := []string{}
	for _, one := range strings.FieldsFunc(written, func(letter rune) bool { return unicode.IsSpace(letter) || letter == ',' }) {
		for _, id := range strings.Split(strings.ReplaceAll(one, "><", "> <"), " ") {
			if known := mailtext.MessageID(id); known != "" && len(found) < mostReferences {
				found = append(found, known)
			}
		}
	}
	return found
}

var dateLayouts = []string{
	"Mon, 2 Jan 2006 15:04:05 -0700", "2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", "Mon, 2 Jan 2006 15:04 -0700",
	"Mon Jan 2 15:04:05 2006", time.RFC3339,
}

func parseDate(written string) *time.Time {
	written = strings.TrimSpace(written)
	moment, err := mail.ParseDate(written)
	for index := 0; err != nil && index < len(dateLayouts); index++ {
		moment, err = time.Parse(dateLayouts[index], written)
	}
	if err != nil {
		return nil
	}
	moment = moment.UTC()
	return &moment
}
