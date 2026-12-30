package whatsapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"testing"

	"aphel/contracts/messaging"
	"aphel/payload"
)

const delivery = `{"entry":[{"changes":[
 {"field":"messages","value":{"metadata":{"phone_number_id":"99"},"messages":[{"id":"outro","from":"1","type":"text"}]}},
 {"field":"messages","value":{"metadata":{"phone_number_id":"10"},
  "contacts":[{"wa_id":"5511999990000","profile":{"name":" Carla\u0007 "}}],
  "messages":[
   {"id":"w1","from":"5511999990000","timestamp":"1767618000","type":"text","text":{"body":" Olá "}},
   {"id":"w2","from":"5511999990000","type":"location","location":{"latitude":-23.5,"longitude":-46}},
   {"id":"w3","from":"551","type":"interactive","interactive":{"list_reply":{"id":"op1","title":"Um"}},"context":{"id":"w0"}},
   {"id":"w4","from":"551","type":"document","document":{"id":"77","filename":"a.pdf","mime_type":"application/pdf"}},
   {"id":"w5","from":"abc","type":"text"},
   {"id":"w6","from":"551","type":"Weird Kind"}],
  "statuses":[{"id":"s1","status":"failed","timestamp":"x","errors":[{"code":131047,"title":"Re-engagement"}]},{"id":"s2","status":"deleted"}]}}]}]}`

func credentials() messaging.Credentials {
	return messaging.Credentials{accessToken: "t", appSecret: "segredo", verifyToken: "abc"}
}

func TestDeliveriesAreReadForTheirOwnNumber(t *testing.T) {
	digest := hmac.New(sha256.New, []byte("segredo"))
	digest.Write([]byte(delivery))
	connection := &messaging.Connection{Config: map[string]any{numberKey: "10"}, Credentials: credentials()}
	header := map[string]string{signatureHeader: "sha256=" + hex.EncodeToString(digest.Sum(nil))}
	batch, err := read(connection, header, []byte(delivery))
	if err != nil || len(batch.Messages) != 5 || len(batch.Statuses) != 1 {
		t.Fatalf("batch %+v, %v", batch, err)
	}
	first, place, choice, file, weird := batch.Messages[0], batch.Messages[1], batch.Messages[2], batch.Messages[3], batch.Messages[4]
	if first.From != "+5511999990000" || *first.FromName != "Carla" || first.Body != "Olá" || *first.SentAt != 1767618000 {
		t.Errorf("text %+v", first)
	}
	if place.Body != "-23.5, -46" || *choice.OptionID != "op1" || choice.Body != "Um" || *choice.InReplyTo != "w0" {
		t.Errorf("location %q, choice %+v", place.Body, choice)
	}
	if file.Body != "a.pdf" || len(file.Attachments) != 1 || *file.Attachments[0].MediaRef != "77" || weird.Type != "unsupported" {
		t.Errorf("document %+v, unknown %q", file, weird.Type)
	}
	if status := batch.Statuses[0]; status.At != nil || *status.Error != "131047 Re-engagement" {
		t.Errorf("status %+v", status)
	}
	header[signatureHeader] = "sha256=00"
	if _, err := read(connection, header, []byte(delivery)); err == nil {
		t.Error("a wrong signature was accepted")
	}
}

func TestSubscriptionNeedsTheToken(t *testing.T) {
	connection := &messaging.Connection{Credentials: credentials()}
	query := map[string]string{"hub.mode": "subscribe", "hub.verify_token": "abc", "hub.challenge": "a-1"}
	if challenge, err := verify(connection, query); err != nil || challenge != "a-1" {
		t.Errorf("challenge %q, %v", challenge, err)
	}
	for key, value := range map[string]string{"hub.mode": "x", "hub.verify_token": "abd", "hub.challenge": "<b>"} {
		changed := map[string]string{"hub.mode": "subscribe", "hub.verify_token": "abc", "hub.challenge": "a-1"}
		changed[key] = value
		if _, err := verify(connection, changed); err == nil {
			t.Errorf("%s=%s was accepted", key, value)
		}
	}
}

func TestRefusalsTellWhetherToTryAgain(t *testing.T) {
	for _, example := range []struct {
		status    int
		body      string
		code      string
		permanent bool
	}{
		{400, `{"error":{"code":131047}}`, messaging.CodeWindowClosed, true},
		{400, `{"error":{"code":190}}`, codeAccess, true},
		{401, `null`, codeAccess, true},
		{400, `{"error":{"code":130429,"message":"slow"}}`, codeProvider, false},
		{503, `null`, codeProvider, false},
		{400, `{"error":{"code":1,"message":" a  b "}}`, codeProvider, true},
	} {
		var answered any
		if err := payload.Decode([]byte(example.body), &answered); err != nil {
			t.Fatal(err)
		}
		var failure *messaging.Failure
		if err := refusal(example.status, answered); !errors.As(err, &failure) || failure.Code != example.code || failure.Permanent != example.permanent {
			t.Errorf("%d %s: %v", example.status, example.body, err)
		}
	}
}

func TestContentFollowsTheGraphFormat(t *testing.T) {
	link := "https://site/x.pdf"
	message := &messaging.Outgoing{Body: "Veja", Media: &messaging.Media{Filename: "x.pdf", URL: &link}, Content: messaging.Content{Type: messaging.TemplateContent, Name: "aviso", Parameters: []string{"Ana"}}}
	composed, err := (&graph{}).compose(t.Context(), message)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := payload.Encode(composed)
	want := `{"template":{"components":[{"parameters":[{"document":{"filename":"x.pdf","link":"https://site/x.pdf"},"type":"document"}],"type":"header"},{"parameters":[{"text":"Ana","type":"text"}],"type":"body"}],"language":{"code":"pt_BR"},"name":"aviso"},"type":"template"}`
	if err != nil || string(encoded) != want {
		t.Errorf("template %s, %v", encoded, err)
	}
	message.Content = messaging.Content{Type: messaging.MediaContent, Kind: "sticker"}
	if composed, err = (&graph{}).compose(t.Context(), message); err != nil || at(composed, "sticker", "caption") != nil {
		t.Errorf("sticker %v, %v", composed, err)
	}
}

func TestOnlyMetaHostsAreFollowed(t *testing.T) {
	for address, known := range map[string]bool{
		"https://lookaside.fbsbx.com/x": true, "http://facebook.com": false, "https://notfacebook.com": false, "https://facebook.com.evil.io": false,
	} {
		if location, err := url.Parse(address); err != nil || ofMeta(location) != known {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestConfigurationIsNormalized(t *testing.T) {
	if normalized, problems := check(map[string]any{numberKey: " 10 ", accountKey: ""}); len(problems) != 0 || normalized[numberKey] != "10" || normalized[accountKey] != nil {
		t.Errorf("normalized %v, problems %v", normalized, problems)
	}
	if _, problems := check(map[string]any{accountKey: "x"}); len(problems) != 2 {
		t.Errorf("problems %v", problems)
	}
}
