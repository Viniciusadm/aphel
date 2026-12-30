package mailtext

import (
	"strings"
	"testing"
)

func TestReplyDropsTheQuotedPart(t *testing.T) {
	for body, expected := range map[string]string{
		"Tudo certo.\n\nEm ter., 3 de mar. de 2026 às 10:00, Ana escreveu:\n> oi":    "Tudo certo.",
		"Ok\n\nOn Tue, Mar 3, 2026 at 10:00 AM Ana <a@b.com>\nwrote:\n> hi":          "Ok",
		"Segue.\n________________________________\nDe: Ana\nEnviado: terça\nPara: B": "Segue.",
		"Feito\n> a\n>\n> b":                              "Feito",
		"> a\nresposta no meio\n> b":                      "> a\nresposta no meio",
		"FYI forwarded message\n-- Original Message --\n": "FYI forwarded message\n-- Original Message --\n",
		"-- mensagem original --\ntexto":                  "-- mensagem original --\ntexto",
	} {
		if reply := Reply(body); reply != expected {
			t.Errorf("%q: %q", body, reply)
		}
	}
}

func TestHTMLBecomesText(t *testing.T) {
	written := `<html><head><title>x</title></head><body><p>Ol&aacute;,&nbsp;tudo   bem?</p><!-- a --><ul><li>um</li><li>dois</li></ul>` +
		`<div style="display:none">oculto</div>linha<br>outra &lt;b&gt; &foo;<script>alert(1)</script></body></html>`
	if text := FromHTML(written); text != "Olá, tudo bem?\n\n- um\n- dois\nlinha\noutra <b> &foo;" {
		t.Errorf("%q", text)
	}
}

func TestSanitizeRemovesWhatRuns(t *testing.T) {
	written := `<p onclick="x()">a</p><script>b</script><a href="javascript:alert(1)">c</a><iframe src="d"></iframe><img src=ok.png>`
	if clean := Sanitize(written); clean != `<p>a</p><a href="#">c</a><img src=ok.png>` {
		t.Error(clean)
	}
}

func TestReadableEmails(t *testing.T) {
	plain := Read("Veja www.exemplo.com <https://www.exemplo.com/>\u200b\n\n\n  [image: logo] Ana <mailto:ana@exemplo.com>", "", false)
	if plain.Designed || plain.Text != "Veja www.exemplo.com\n\n   Ana" {
		t.Errorf("%+v", plain)
	}
	letter := Read("curto", "<style>a</style><table><tr><td>Uma oferta grande para o cliente</td></tr></table>", false)
	if !letter.Designed || letter.Text != "Uma oferta grande para o cliente" {
		t.Errorf("%+v", letter)
	}
	reply := Read("Ok\n\nEm ter., Ana escreveu:\n> oi", "<table><table>", false)
	if reply.Designed {
		t.Error("a reply is never a designed letter")
	}
}

func TestAddresses(t *testing.T) {
	if Phone("+55 (11) 98888-7777") != "+5511988887777" || Phone("0800 123 4567") != "" || Phone("abc") != "" || Phone("") != "" {
		t.Error("phones")
	}
	if Email(" <ANA@Exemplo.com> ") != "ana@exemplo.com" || Email("ana@exemplo") != "" || Email("a b@c.com") != "" {
		t.Error("e-mails")
	}
	if MessageID("<a@b>") != "a@b" || MessageID("a b") != "" || MessageID(strings.Repeat("a", 251)) != "" {
		t.Error("message ids")
	}
	first, last := SplitName(" Ana Maria Lima ")
	if first != "Ana" || last == nil || *last != "Maria Lima" {
		t.Error(first, last)
	}
	if _, last := SplitName("Ana"); last != nil {
		t.Error("a single name has no last name")
	}
	if Truncate("abcdef", 4) != "abc…" || SingleLine(" a \n b ", 10) != "a b" || Clean("a\r\nb\x00\r") != "a\nb" {
		t.Error("cleaning")
	}
}

func TestMentions(t *testing.T) {
	body := "Oi @[Ana Lima](user:0190B0A0-0000-7000-8000-000000000001) e @[Ana Lima](user:0190b0a0-0000-7000-8000-000000000001)"
	if ids := Mentions(body); len(ids) != 1 || ids[0] != "0190b0a0-0000-7000-8000-000000000001" {
		t.Error(ids)
	}
	if text := MentionsAsText(body); text != "Oi @Ana Lima e @Ana Lima" {
		t.Error(text)
	}
}
