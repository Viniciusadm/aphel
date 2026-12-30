package google

import (
	"encoding/json"
	"testing"

	"aphel/oauth"
)

func TestEventsAreRead(t *testing.T) {
	var found event
	if err := json.Unmarshal([]byte(`{"id":"e1","status":"confirmed","summary":"Reunião","start":{"dateTime":"2026-01-05T10:00:00-03:00"},"end":{"dateTime":"2026-01-05T11:00:00-03:00"},
		"attendees":[{"self":true,"email":"a@b.com","responseStatus":"accepted"},{"email":"c@d.com"},{"resource":true,"email":"sala@b.com"}]}`), &found); err != nil {
		t.Fatal(err)
	}
	remote := found.remote()
	if remote.Start == nil || remote.Start.UTC().Hour() != 13 || remote.AllDay || len(remote.Attendees) != 1 || remote.Attendees[0] != "c@d.com" {
		t.Fatalf("%+v", remote)
	}
	if span, busy := found.occupies(); !busy || span.To.Sub(span.From).Hours() != 1 {
		t.Error("the meeting occupies one hour")
	}
	found.Attendees[0].Answer = "declined"
	if _, busy := found.occupies(); busy {
		t.Error("declined meetings are free")
	}
	day := event{Start: &moment{Date: "2026-01-05"}, End: &moment{Date: "2026-01-06"}}
	if start, allDay := day.Start.read(); start == nil || !allDay {
		t.Error("all-day events start at midnight")
	}
}

func TestHistoryIsReadAsNumberOrText(t *testing.T) {
	for _, written := range []string{`{"historyId":12}`, `{"historyId":"12"}`} {
		var page mailPage
		if err := json.Unmarshal([]byte(written), &page); err != nil || page.HistoryID != "12" {
			t.Errorf("%s: %v %v", written, page.HistoryID, err)
		}
	}
}

func TestRawMessages(t *testing.T) {
	if string(decoded("b2k=")) != "oi" || string(decoded("b2\nk")) != "oi" || decoded("%%") != nil {
		t.Error("raw messages accept padding and breaks")
	}
}

func TestVerifiedEmail(t *testing.T) {
	if _, err := verifiedEmail(oauth.Claims{"email": "a@b.com"}, nil); err == nil {
		t.Error("accepted an e-mail that was not verified")
	}
	if email, err := verifiedEmail(oauth.Claims{"email": "a@b.com", "email_verified": true}, nil); err != nil || email != "a@b.com" {
		t.Errorf("%s %v", email, err)
	}
	if !account.Login.Issued("accounts.google.com", nil, nil) || account.Login.Issued("https://evil", nil, nil) {
		t.Error("issuers")
	}
}
