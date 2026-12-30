package mailboxes

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime/quotedprintable"
	"slices"
	"strings"

	"aphel/mailtext"
)

const (
	deepest      = 20
	plainText    = "text/plain"
	htmlText     = "text/html"
	wholeMessage = "message/rfc822"
	unknownType  = "application/octet-stream"
	alternative  = "multipart/alternative"
	related      = "multipart/related"
	digest       = "multipart/digest"
	hasNoType    = ""
)

type part struct {
	headers headers
	content *content
	parent  string
	index   int
	raw     []byte
}

type level struct {
	kind                 string
	needsHTML, needsText bool
	alternative          bool
}

type parser struct {
	html, text  []*part
	attachments []*part
}

func (p *part) kind() string {
	switch {
	case p.content != nil:
		return p.content.kind
	case p.parent == digest:
		return wholeMessage
	}
	return hasNoType
}

func (p *part) isText() bool {
	return p.kind() == hasNoType || strings.HasPrefix(p.kind(), "text/")
}

func (p *part) parameter(name string) string {
	if p.content == nil {
		return ""
	}
	return p.content.parameter(name)
}

func (p *part) disposition() *content { return parseContent(p.headers.get("Content-Disposition")) }

func (p *part) bytes() []byte {
	switch strings.ToLower(strings.TrimSpace(p.headers.get("Content-Transfer-Encoding"))) {
	case "base64":
		return decodeBase64(p.raw)
	case "quoted-printable":
		decoded, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(p.raw)))
		if err != nil {
			return lenientQuoted(p.raw)
		}
		return decoded
	}
	return p.raw
}

func (p *part) written() string { return decodeCharset(p.bytes(), p.parameter("charset")) }

func decodeBase64(raw []byte) []byte {
	kept := make([]byte, 0, len(raw))
	for _, letter := range raw {
		if letter >= 'A' && letter <= 'Z' || letter >= 'a' && letter <= 'z' || letter >= '0' && letter <= '9' || letter == '+' || letter == '/' {
			kept = append(kept, letter)
		}
	}
	if len(kept)%4 == 1 {
		kept = kept[:len(kept)-1]
	}
	decoded := make([]byte, base64.RawStdEncoding.DecodedLen(len(kept)))
	count, _ := base64.RawStdEncoding.Decode(decoded, kept)
	return decoded[:count]
}

func lenientQuoted(raw []byte) []byte {
	decoded := make([]byte, 0, len(raw))
	for index := 0; index < len(raw); index++ {
		if raw[index] != '=' {
			decoded = append(decoded, raw[index])
			continue
		}
		rest := raw[index+1:]
		switch {
		case bytes.HasPrefix(rest, []byte("\r\n")):
			index += 2
		case bytes.HasPrefix(rest, []byte("\n")):
			index++
		case len(rest) > 1 && hexadecimal(rest[0]) >= 0 && hexadecimal(rest[1]) >= 0:
			decoded = append(decoded, byte(hexadecimal(rest[0])<<4|hexadecimal(rest[1])))
			index += 2
		default:
			decoded = append(decoded, '=')
		}
	}
	return decoded
}

func hexadecimal(letter byte) int {
	return bytes.IndexByte([]byte("0123456789ABCDEF"), bytes.ToUpper([]byte{letter})[0])
}

func splitParts(raw []byte, boundary string) [][]byte {
	marker := []byte("--" + boundary)
	var parts [][]byte
	start, position := -1, 0
	for position < len(raw) {
		line, rest := cutLine(raw[position:])
		if bytes.HasPrefix(line, marker) {
			if start >= 0 {
				parts = append(parts, trimBreak(raw[start:position]))
			}
			start = len(raw) - len(rest)
			if bytes.HasPrefix(line[len(marker):], []byte("--")) {
				return parts
			}
		}
		position = len(raw) - len(rest)
	}
	if start >= 0 && start < len(raw) {
		parts = append(parts, raw[start:])
	}
	return parts
}

func trimBreak(raw []byte) []byte {
	return bytes.TrimSuffix(bytes.TrimSuffix(raw, []byte("\n")), []byte("\r"))
}

func (p *parser) walk(raw []byte, inside *level, index, depth int) {
	found, body := readHeaders(raw)
	one := &part{headers: found, content: parseContent(found.get("Content-Type")), parent: inside.kind, index: index, raw: body}
	boundary := one.parameter("boundary")
	if !strings.HasPrefix(one.kind(), "multipart/") || boundary == "" || depth == deepest {
		p.place(one, inside)
		return
	}
	inner := &level{kind: one.kind(), needsHTML: inside.needsHTML, needsText: inside.needsText, alternative: inside.alternative || one.kind() == alternative}
	html, text := len(p.html), len(p.text)
	for position, content := range splitParts(body, boundary) {
		p.walk(content, inner, position+1, depth+1)
	}
	if inner.kind != alternative || !inside.needsHTML || !inside.needsText {
		return
	}
	switch {
	case len(p.text) == text && len(p.html) != html:
		p.text = append(p.text, p.html[html:]...)
	case len(p.html) == html && len(p.text) != text:
		p.html = append(p.html, p.text[text:]...)
	}
}

func (p *parser) place(one *part, inside *level) {
	kind := one.kind()
	shown := slices.Contains([]string{hasNoType, plainText, htmlText}, kind)
	media := strings.HasPrefix(kind, "image/") || strings.HasPrefix(kind, "audio/") || strings.HasPrefix(kind, "video/")
	html, text := false, false
	switch {
	case inside.kind == alternative:
		html, text = kind == htmlText, kind == plainText || kind == hasNoType
	case (shown || media) && one.inBody(inside, media):
		if inside.alternative && kind == htmlText {
			inside.needsText = false
		}
		if inside.alternative && (kind == plainText || kind == hasNoType) {
			inside.needsHTML = false
		}
		html, text = inside.needsHTML, inside.needsText
	}
	if html {
		p.html = append(p.html, one)
	}
	if text {
		p.text = append(p.text, one)
	}
	if !one.isText() || kind == htmlText && !html || kind != htmlText && !text {
		p.attachments = append(p.attachments, one)
	}
}

func (p *part) inBody(inside *level, media bool) bool {
	if disposition := p.disposition(); disposition != nil && disposition.kind == "attachment" {
		return false
	}
	return p.index <= 1 || inside.kind != related && (media || p.parameter("name") == "")
}

func Parse(raw []byte) *Fetched {
	known, _ := readHeaders(raw)
	if len(known) == 0 {
		return nil
	}
	parsed := &parser{}
	parsed.walk(raw, &level{needsHTML: true, needsText: true}, 1, 0)
	message := &Fetched{
		MessageID: mailtext.MessageID(known.get("Message-ID")), References: parseIDs(known.get("References")), Subject: strings.TrimSpace(known.text("Subject")),
		To: parseAddresses(known.get("To")), Cc: parseAddresses(known.get("Cc")), Bcc: parseAddresses(known.get("Bcc")), ReplyTo: parseAddresses(known.get("Reply-To")),
		Date: parseDate(known.get("Date")), AutoSubmitted: known.get("Auto-Submitted"), Bulk: IsBulk(known.get("List-Unsubscribe"), known.get("Precedence")),
		ReportFor: parsed.reportFor(), Attachments: parsed.files(),
	}
	if answered := parseIDs(known.get("In-Reply-To")); len(answered) > 0 {
		message.InReplyTo = answered[0]
	}
	if senders := parseAddresses(known.get("From")); len(senders) > 0 {
		message.From = &senders[0]
	}
	if described := parseContent(known.get("Content-Type")); described != nil {
		message.ContentType = described.describe()
	}
	message.HTML, message.Text = parsed.bodies()
	return message
}

func (p *parser) bodies() (html, text *string) {
	if len(p.html) > 0 && p.html[0].kind() == htmlText {
		written := p.html[0].written()
		html = &written
	}
	if len(p.text) == 0 || !p.text[0].isText() {
		return html, nil
	}
	written := p.text[0].written()
	if p.text[0].kind() == htmlText {
		written = mailtext.FromHTML(written)
	}
	return html, &written
}

func (p *parser) reportFor() string {
	for _, one := range p.attachments {
		if !slices.Contains([]string{wholeMessage, "message/global", "text/rfc822-headers"}, one.kind()) {
			continue
		}
		inner, _ := readHeaders(one.bytes())
		if id := mailtext.MessageID(inner.get("Message-ID")); id != "" {
			return id
		}
	}
	return ""
}

func (p *parser) files() []Attachment {
	found := make([]Attachment, len(p.attachments))
	for index, one := range p.attachments {
		disposition := one.disposition()
		id := mailtext.MessageID(one.headers.get("Content-ID"))
		if len(id) > longestID {
			id = ""
		}
		file := Attachment{Name: one.name(disposition), Type: one.kind(), Content: one.bytes(), ContentID: id, Inline: id != ""}
		if disposition != nil {
			file.Inline = disposition.kind == "inline"
		}
		if file.Type == hasNoType {
			file.Type = unknownType
		}
		found[index] = file
	}
	return found
}

func (p *part) name(disposition *content) string {
	name := ""
	if disposition != nil {
		name = strings.TrimSpace(disposition.parameter("filename"))
	}
	if name == "" {
		name = strings.TrimSpace(p.parameter("name"))
	}
	switch {
	case name != "":
		return name
	case p.kind() == wholeMessage:
		return "message.eml"
	}
	return "attachment"
}
