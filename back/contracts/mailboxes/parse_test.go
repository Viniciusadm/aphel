package mailboxes

import (
	"strings"
	"testing"

	"aphel/contracts/email"
)

func lines(text string) []byte { return []byte(strings.ReplaceAll(text, "\n", "\r\n")) }

func TestReadsAMultipartMessage(t *testing.T) {
	found := Parse(lines(`From: "Dias, Carla" <Carla@Acme.com>
To: ana@empresa.com.br, =?UTF-8?B?Sm/Do28=?= <joao@acme.com>
Subject: =?ISO-8859-1?Q?Or=E7amento?= final
Message-ID: <m1@acme.com>
References: <a@acme.com>
 <b@acme.com>
Date: Mon, 05 Jan 2026 10:00:00 -0300
Content-Type: multipart/mixed; boundary="fora"

--fora
Content-Type: multipart/alternative; boundary=dentro

--dentro
Content-Type: text/plain; charset=UTF-8
Content-Transfer-Encoding: quoted-printable

Ol=C3=A1=
 Ana
--dentro
Content-Type: text/html

<p>Oi</p>
--dentro--
--fora
Content-Type: application/pdf; name="nota.pdf"
Content-Disposition: attachment; filename="nota.pdf"
Content-Transfer-Encoding: base64

b2k=
--fora--
`))
	if found.From == nil || found.From.Address != "carla@acme.com" || *found.From.Name != "Dias, Carla" {
		t.Fatalf("from: %+v", found.From)
	}
	if len(found.To) != 2 || *found.To[1].Name != "João" {
		t.Fatalf("to: %+v", found.To)
	}
	if found.Subject != "Orçamento final" || len(found.References) != 2 || found.Date == nil || found.Date.UTC().Hour() != 13 {
		t.Fatalf("headers: %+v", found)
	}
	if found.Text == nil || strings.TrimSpace(*found.Text) != "Olá Ana" || found.HTML == nil || !strings.Contains(*found.HTML, "Oi") {
		t.Fatalf("bodies: %v %v", found.Text, found.HTML)
	}
	if len(found.Attachments) != 1 || found.Attachments[0].Name != "nota.pdf" || string(found.Attachments[0].Content) != "oi" {
		t.Fatalf("attachments: %+v", found.Attachments)
	}
}

func TestReadsBrokenMessages(t *testing.T) {
	for _, raw := range []string{"Content-Type: multipart/mixed; boundary=x\r\n\r\n--x", "Content-Type: multipart/mixed\r\n\r\noi", "From: <\r\nTo: ,,;\r\n\r\n"} {
		if Parse([]byte(raw)) == nil {
			t.Errorf("no message for %q", raw)
		}
	}
	nested := strings.Repeat("Content-Type: multipart/mixed; boundary=x\r\n\r\n--x\r\n", 5000)
	Parse([]byte(nested))
}

func TestMessagesWithoutHeadersAreLeftOut(t *testing.T) {
	for _, raw := range []string{"", "\r\n", "Subject"} {
		if Parse([]byte(raw)) != nil {
			t.Errorf("read %q", raw)
		}
	}
}

func TestReadsTextWithoutCharset(t *testing.T) {
	found := Parse([]byte("Content-Type: text/plain\r\n\r\nOr\xe7amento"))
	if found.Text == nil || *found.Text != "Orçamento" {
		t.Fatalf("text: %v", found.Text)
	}
}

func TestBuiltMessageIsReadBack(t *testing.T) {
	name, html := "Ana Souza é", "<p>Olá</p>"
	raw, err := (&Outgoing{
		MessageID: "<x@empresa.com.br>", From: email.Address{Address: "ana@empresa.com.br", Name: &name}, To: []email.Address{{Address: "c@acme.com"}},
		Subject: "Orçamento", Text: "Olá", HTML: &html, References: []string{"<a@acme.com>"},
		Attachments: []Attachment{{Name: "relatório.txt", Type: "text/plain", Content: []byte("oi")}},
	}).Build()
	if err != nil {
		t.Fatal(err)
	}
	found := Parse(raw)
	if found.Subject != "Orçamento" || *found.From.Name != name || strings.TrimSpace(*found.Text) != "Olá" || !strings.Contains(*found.HTML, "Olá") {
		t.Fatalf("read back: %+v", found)
	}
	if len(found.Attachments) != 1 || found.Attachments[0].Name != "relatório.txt" || string(found.Attachments[0].Content) != "oi" {
		t.Fatalf("attachments: %+v", found.Attachments)
	}
}

func TestBuildRefusesHeaderInjection(t *testing.T) {
	name := "Ana\r\nBcc: x@y.com"
	raw, err := (&Outgoing{MessageID: "<x@e.com>", From: email.Address{Address: "a@e.com", Name: &name}, To: []email.Address{{Address: "c@e.com"}}, Subject: "a\r\nBcc: z@y.com", Text: "x"}).Build()
	if err == nil && strings.Contains(string(raw), "\nBcc:") {
		t.Fatalf("injected header: %s", raw)
	}
}
