package mail

import (
	"bytes"
	"cmp"
	"mime"
	"net/mail"
	"strings"
	"time"
)

type Address struct {
	Name    string
	Address string
}

type Draft struct {
	From        Address
	To          []Address
	Cc          []Address
	Bcc         []Address
	Subject     string
	MessageID   string
	InReplyTo   string
	References  []string
	Text        string
	HTML        *string
	Attachments []Attachment
}

func (a Address) String() string { return (&mail.Address{Name: a.Name, Address: a.Address}).String() }

func headersOf(from, subject string, now time.Time, more ...[2]string) [][2]string {
	headers := append([][2]string{{"From", from}}, more...)
	return append(headers, [2]string{"Subject", mime.QEncoding.Encode("utf-8", subject)}, [2]string{"Date", now.Format(time.RFC1123Z)}, [2]string{"MIME-Version", "1.0"})
}

func write(headers [][2]string, content part) []byte {
	var output bytes.Buffer
	for _, header := range headers {
		output.WriteString(header[0] + ": " + header[1] + "\r\n")
	}
	for _, name := range []string{"Content-Type", "Content-Transfer-Encoding"} {
		if value := content.header.Get(name); value != "" {
			output.WriteString(name + ": " + value + "\r\n")
		}
	}
	output.WriteString("\r\n")
	output.Write(content.body)
	return output.Bytes()
}

func listed(addresses []Address) string {
	written := make([]string, len(addresses))
	for index, address := range addresses {
		written[index] = address.String()
	}
	return strings.Join(written, ",\r\n ")
}

func bracketed(ids ...string) string {
	return "<" + strings.Join(ids, ">\r\n <") + ">"
}

func (d *Draft) Encode(now time.Time) []byte {
	var headers [][2]string
	for _, known := range []struct {
		name      string
		addresses []Address
	}{{"To", d.To}, {"Cc", d.Cc}, {"Bcc", d.Bcc}} {
		if len(known.addresses) > 0 {
			headers = append(headers, [2]string{known.name, listed(known.addresses)})
		}
	}
	headers = append(headers, [2]string{"Message-ID", bracketed(d.MessageID)})
	if d.InReplyTo != "" {
		headers = append(headers, [2]string{"In-Reply-To", bracketed(d.InReplyTo)})
	}
	if len(d.References) > 0 {
		headers = append(headers, [2]string{"References", bracketed(d.References...)})
	}
	body := textPart("text/plain; charset=utf-8", d.Text)
	if d.HTML != nil {
		body = together("alternative", []part{body, textPart("text/html; charset=utf-8", *d.HTML)})
	}
	attachments := make([]Attachment, len(d.Attachments))
	for index, attachment := range d.Attachments {
		attachment.Type = cmp.Or(attachment.Type, "application/octet-stream")
		attachments[index] = attachment
	}
	return write(headersOf(d.From.String(), d.Subject, now, headers...), with(body, attachments))
}
