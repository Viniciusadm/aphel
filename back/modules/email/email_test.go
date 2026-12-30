package email

import (
	"strings"
	"testing"

	contract "aphel/contracts/email"
	"aphel/contracts/mailboxes"
	"aphel/contracts/messaging"
)

func TestTokensAreSigned(t *testing.T) {
	key, other := readSigner(newSigningKey()), readSigner(newSigningKey())
	written := key.token("01900000-0000-7000-8000-000000000001", 3)
	found := readToken(written)
	if found == nil || !found.signedWith(key) || found.signedWith(other) {
		t.Fatalf("token: %+v", found)
	}
	for _, broken := range []string{"", "x", written[1:], written + "a", strings.Repeat("a", 5000)} {
		if found := readToken(broken); found != nil && found.signedWith(key) {
			t.Errorf("accepted %q", broken)
		}
	}
}

func TestSafeLocation(t *testing.T) {
	for address, want := range map[string]bool{"https://a.com/x?b=1": true, "https://a.com/\r\nSet-Cookie: x": false} {
		if got := safeLocation(address); got != want {
			t.Errorf("%q: %v", address, got)
		}
	}
}

func TestHTMLIsCleaned(t *testing.T) {
	clean := cleanHTML(`<p onclick="x()">Oi <script>alert(1)</script><a href="javascript:x()">a</a><a href="https://a.com">b</a><iframe src="https://a.com"></iframe><img src=x onerror=y></p>`)
	for _, refused := range []string{"onclick", "script", "alert", "iframe", "onerror"} {
		if strings.Contains(clean, refused) {
			t.Errorf("%s left in %s", refused, clean)
		}
	}
	if !strings.Contains(clean, `href="https://a.com"`) {
		t.Errorf("link lost: %s", clean)
	}
}

func TestOutsiders(t *testing.T) {
	known := outsidersOf([]string{"admin@empresa.com.br"}, []Block{{Kind: "domain", Value: "bloqueado.com"}, {Kind: "address", Value: "x@livre.com"}})
	for address, want := range map[string]bool{"admin@empresa.com.br": false, "a@bloqueado.com": false, "a@sub.bloqueado.com": false, "x@livre.com": false, "y@livre.com": true} {
		if got := known.has(address); got != want {
			t.Errorf("%s: %v", address, got)
		}
	}
}

func TestNames(t *testing.T) {
	name := "  Ana Maria Souza "
	if first, last := personName(&name, "a@b.com"); first != "Ana" || last == nil || *last != "Maria Souza" {
		t.Errorf("%s %v", first, last)
	}
	if first, last := personName(nil, "ana@b.com"); first != "ana" || last != nil {
		t.Errorf("%s %v", first, last)
	}
	if plainSubject("Re: ENC: Pedido") != "Pedido" && plainSubject("Re: ENC: Pedido") != "pedido" {
		t.Errorf("subject: %q", plainSubject("Re: ENC: Pedido"))
	}
}

func TestOutgoingPatches(t *testing.T) {
	text := "oi"
	outgoing := &Outgoing{Subject: "a", Body: Body{Text: &text}}
	if err := outgoing.patch([]map[string]any{{"subject": "b"}, {"body": map[string]any{"html": "<p>x<script>y</script></p>"}}}); err != nil {
		t.Fatal(err)
	}
	if outgoing.Subject != "b" || strings.Contains(textOr(outgoing.Body.HTML), "script") {
		t.Errorf("patched: %+v", outgoing)
	}
	if outgoing.patch([]map[string]any{{"subject": 1}}) == nil || outgoing.patch([]map[string]any{{"body": map[string]any{"text": nil, "html": nil}}}) == nil {
		t.Error("accepted an invalid patch")
	}
	if err := outgoing.patch([]map[string]any{{"other": 1}}); err != nil {
		t.Errorf("unknown keys are ignored: %v", err)
	}
}

func TestVisibility(t *testing.T) {
	if private.accessOf(false) != hidden || private.accessOf(true) != complete {
		t.Error("private conversations are only for the owner")
	}
	if _, known := parseVisibility("x"); known {
		t.Error("accepted an unknown visibility")
	}
}

func TestChannelConfiguration(t *testing.T) {
	channel := newChannel()
	normalized, problems := channel.Check(map[string]any{"address": " Ola@Empresa.com.br ", "imap_host": "IMAP.empresa.com.br", "smtp_host": "smtp.empresa.com.br"})
	if len(problems) != 0 || normalized["address"] != "ola@empresa.com.br" || normalized["imap_port"] != 993 || normalized["imap_username"] != "ola@empresa.com.br" {
		t.Fatalf("%v %v", normalized, problems)
	}
	if _, problems = channel.Check(map[string]any{"imap_port": 0, "smtp_host": "-x", "smtp_security": "none"}); len(problems) != 5 {
		t.Errorf("problems: %v", problems)
	}
}

func TestChannelFailures(t *testing.T) {
	for want, refused := range map[string]*mailboxes.Failure{
		"imap_auth_failed": mailboxes.Fail(mailboxes.Authentication, "the IMAP server refused"), "smtp_auth_failed": mailboxes.Fail(mailboxes.Authentication, "the SMTP server refused"),
		"messaging_provider_timeout": mailboxes.Fail(mailboxes.Unreachable, "the IMAP server did not answer in time"), "smtp_rejected": mailboxes.Fail(mailboxes.Rejected, "SMTP 550"),
	} {
		if got := channelFailure(refused).(*messaging.Failure); got.Code != want {
			t.Errorf("%s: %s", want, got.Code)
		}
	}
}

func TestInboundMessages(t *testing.T) {
	html, id := `<p>Oi<img src="cid:logo"></p>`, "INBOX:1:7"
	arrived := inboundOf(&mailboxes.Fetched{
		ProviderID: &id, From: &contract.Address{Address: "C@Acme.com"}, HTML: &html,
		Attachments: []mailboxes.Attachment{{Name: "logo.png", Type: "image/png", Content: []byte("x"), ContentID: "<logo>", Inline: true}, {Name: "a.pdf", Type: "application/pdf", Content: []byte("x")}},
	}, 1, 7, "ana@empresa.com.br")
	if arrived == nil || arrived.From != "c@acme.com" || arrived.ExternalID != "imap-1-7" || len(arrived.Attachments) != 1 || *arrived.Attachments[0].MediaRef != "INBOX:1:7#1" {
		t.Fatalf("inbound: %+v", arrived)
	}
	if inboundOf(&mailboxes.Fetched{From: &contract.Address{Address: "ana@empresa.com.br"}}, 1, 7, "ana@empresa.com.br") != nil {
		t.Error("own messages are not received")
	}
}
