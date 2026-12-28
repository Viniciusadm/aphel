package mail

import (
	"bytes"
	"encoding/base64"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"slices"
	"time"
)

type Message struct {
	To          string
	Subject     string
	HTML        string
	Text        string
	Invite      *Invite
	Attachments []Attachment
}

type Invite struct {
	Method  string
	Content string
}

type Attachment struct {
	Name    string
	Type    string
	Content []byte
}

type part struct {
	header textproto.MIMEHeader
	body   []byte
}

const base64Line = 76

func (m Message) encode(from, to *mail.Address, now time.Time) []byte {
	content := m.content()
	var output bytes.Buffer
	for _, header := range [][2]string{
		{"From", from.String()},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", m.Subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"MIME-Version", "1.0"},
		{"Content-Type", content.header.Get("Content-Type")},
	} {
		output.WriteString(header[0] + ": " + header[1] + "\r\n")
	}
	output.WriteString("\r\n")
	output.Write(content.body)
	return output.Bytes()
}

func (m Message) content() part {
	versions := []part{textPart("text/plain; charset=utf-8", m.Text), textPart("text/html; charset=utf-8", m.HTML)}
	attachments := slices.Clone(m.Attachments)
	if m.Invite != nil {
		versions = append(versions, textPart("text/calendar; method="+m.Invite.Method+"; charset=UTF-8", m.Invite.Content))
		attachments = append([]Attachment{{"invite.ics", "application/ics; method=" + m.Invite.Method, []byte(m.Invite.Content)}}, attachments...)
	}
	body := together("alternative", versions)
	if len(attachments) == 0 {
		return body
	}
	parts := []part{body}
	for _, attachment := range attachments {
		parts = append(parts, attachment.encoded())
	}
	return together("mixed", parts)
}

func textPart(kind, text string) part {
	var body bytes.Buffer
	writer := quotedprintable.NewWriter(&body)
	writer.Write([]byte(text))
	writer.Close()
	return part{textproto.MIMEHeader{"Content-Type": {kind}, "Content-Transfer-Encoding": {"quoted-printable"}}, body.Bytes()}
}

func (a Attachment) encoded() part {
	var body bytes.Buffer
	for line := range slices.Chunk([]byte(base64.StdEncoding.EncodeToString(a.Content)), base64Line) {
		body.Write(line)
		body.WriteString("\r\n")
	}
	return part{textproto.MIMEHeader{
		"Content-Type":              {a.Type},
		"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": a.Name})},
		"Content-Transfer-Encoding": {"base64"},
	}, body.Bytes()}
}

func together(kind string, parts []part) part {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, one := range parts {
		if target, err := writer.CreatePart(one.header); err == nil {
			target.Write(one.body)
		}
	}
	writer.Close()
	return part{textproto.MIMEHeader{"Content-Type": {"multipart/" + kind + "; boundary=\"" + writer.Boundary() + "\""}}, body.Bytes()}
}
