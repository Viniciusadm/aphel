package microsoft

import (
	"encoding/json"
	"testing"

	"aphel/module"
	"aphel/oauth"
)

const (
	directory = "https://login.microsoftonline.com/01900000-0000-7000-8000-000000000001/v2.0"
	other     = "01900000-0000-7000-8000-000000000002"
)

func TestIssuers(t *testing.T) {
	for _, known := range []struct {
		tenant string
		issuer string
		want   bool
	}{
		{"", directory, true}, {"empresa.com.br", directory, true}, {other, directory, false}, {"01900000-0000-7000-8000-000000000001", directory, true},
		{"", "https://login.microsoftonline.com/x/v2.0", false}, {"", "https://evil/01900000-0000-7000-8000-000000000001/v2.0", false}, {"empresa", directory, false},
	} {
		if got := issued(known.issuer, nil, module.Settings{tenantSetting: known.tenant}); got != known.want {
			t.Errorf("%s %s: %v", known.tenant, known.issuer, got)
		}
	}
}

func TestVerifiedEmail(t *testing.T) {
	settings := module.Settings{"domains": "empresa.com.br"}
	for _, known := range []struct {
		claims oauth.Claims
		want   string
	}{
		{oauth.Claims{"email": "a@b.com", "xms_edov": true}, "a@b.com"}, {oauth.Claims{"email": "a@b.com"}, ""},
		{oauth.Claims{"preferred_username": "ana@empresa.com.br"}, "ana@empresa.com.br"}, {oauth.Claims{"preferred_username": "ana@fora.com"}, ""},
	} {
		if got, _ := verifiedEmail(known.claims, settings); got != known.want {
			t.Errorf("%v: %q", known.claims, got)
		}
	}
	if _, err := verifiedEmail(oauth.Claims{"preferred_username": "ana@empresa.com.br"}, nil); err == nil {
		t.Error("without domains the user name is not enough")
	}
}

func TestEventsAreRead(t *testing.T) {
	var found event
	if err := json.Unmarshal([]byte(`{"id":"e1","subject":"Reunião","showAs":"busy","body":{"content":"pauta"},"start":{"dateTime":"2026-01-05T10:00:00.0000000","timeZone":"UTC"},
		"end":{"dateTime":"2026-01-05T11:00:00.0000000","timeZone":"UTC"},"attendees":[{"type":"required","emailAddress":{"address":"c@d.com"}},{"type":"resource","emailAddress":{"address":"sala@b.com"}}]}`), &found); err != nil {
		t.Fatal(err)
	}
	remote := found.remote()
	if remote.Start == nil || remote.Start.Hour() != 10 || remote.Description != "pauta" || len(remote.Attendees) != 1 || remote.Canceled {
		t.Fatalf("%+v", remote)
	}
	if _, busy := found.occupies(); !busy {
		t.Error("the meeting is busy")
	}
	if found.ShowAs = "free"; found.remote().ID == "" {
		t.Error("free events are still read")
	}
	if _, busy := found.occupies(); busy {
		t.Error("free events do not occupy")
	}
	if trusted("https://graph.microsoft.com.evil/x") {
		t.Error("only links of Graph are followed")
	}
}
