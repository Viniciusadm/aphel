package messaging

import (
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/fault"
)

func options(titles ...string) []messaging.ChoiceOption {
	found := make([]messaging.ChoiceOption, len(titles))
	for index, title := range titles {
		found[index] = messaging.ChoiceOption{ID: title, Title: title}
	}
	return found
}

func TestContentFollowsTheRulesOfTheChannel(t *testing.T) {
	phone, mail := messaging.FamilyLimits(messaging.WhatsApp), &messaging.Limits{MaxBody: 100, Media: true}
	buttons := func(titles ...string) messaging.Content {
		return messaging.Content{Type: messaging.ButtonsContent, Options: options(titles...)}
	}
	list := func(button string, titles ...string) messaging.Content {
		return messaging.Content{Type: messaging.ListContent, Button: button, Sections: []messaging.ChoiceSection{{Options: options(titles...)}}}
	}
	for name, example := range map[string]struct {
		limits  *messaging.Limits
		body    string
		content messaging.Content
		field   string
	}{
		"text":                 {phone, "a", messaging.Content{Type: messaging.TextContent}, ""},
		"empty text":           {phone, "", messaging.Content{Type: messaging.TextContent}, "body"},
		"buttons":              {phone, "a", buttons("Um", "Dois"), ""},
		"buttons without body": {phone, "", buttons("Um"), "body"},
		"too many buttons":     {phone, "a", buttons("1", "2", "3", "4"), "content.options"},
		"repeated button":      {phone, "a", buttons("1", "1"), "content.options"},
		"long button":          {phone, "a", buttons(strings.Repeat("é", 21)), "content.options"},
		"buttons by e-mail":    {mail, "a", buttons("Um"), "content.options"},
		"no limits":            {nil, "a", buttons("Um"), "content"},
		"list":                 {phone, "a", list("Ver", "Um"), ""},
		"list without button":  {phone, "a", list(" ", "Um"), "content.button"},
		"empty list":           {phone, "a", list("Ver"), "content.sections"},
		"template":             {phone, "", messaging.Content{Type: messaging.TemplateContent, Name: "x", Language: "pt_BR"}, ""},
		"template by e-mail":   {mail, "", messaging.Content{Type: messaging.TemplateContent, Name: "x", Language: "pt_BR"}, "content"},
		"unnamed template":     {phone, "", messaging.Content{Type: messaging.TemplateContent, Language: "pt_BR"}, "content.name"},
		"unknown media":        {phone, "", messaging.Content{Type: messaging.MediaContent, Kind: "x"}, "content.kind"},
	} {
		field, err := "", (&outgoing{example.body, example.content}).check(t.Context(), example.limits)
		if err != nil {
			field = fault.From(err).Fields[0].Field
		}
		if field != example.field {
			t.Errorf("%s: refused %q, want %q", name, field, example.field)
		}
	}
}

func TestFilterReadsTheQuery(t *testing.T) {
	scope := access.NewScope("me", "", nil)
	id := clock.NewID()
	wanted, page, err := parseFilter(scope, url.Values{
		"status": {"open"}, "assignee": {"me"}, "unread": {"1"}, "search": {" a \n b "}, "page": {"2"}, "per_page": {"10"}, "record_type": {"custom.x"}, "record_id": {id},
	})
	if err != nil || wanted.assignee != "me" || !wanted.unread || wanted.search != "a b" || page.Offset() != 10 || wanted.linked == nil || wanted.linked.ID != id {
		t.Errorf("filter %+v, page %+v, %v", wanted, page, err)
	}
	for key, value := range map[string]string{"status": "x", "assignee": "x", "channel_id": "x", "page": "0", "per_page": "101", "record_type": "custom.x", "record_id": id} {
		if _, _, err := parseFilter(scope, url.Values{key: {value}}); err == nil {
			t.Errorf("%s=%s was accepted", key, value)
		}
	}
}

func TestReplyWindowFollowsTheLastReceivedMessage(t *testing.T) {
	provider := &messaging.Channel{Limits: messaging.FamilyLimits(messaging.WhatsApp)}
	own := &channel{compiled: provider}
	recent, old := &clock.Moment{Time: clock.Now().Add(-time.Hour)}, &clock.Moment{Time: clock.Now().Add(-25 * time.Hour)}
	if !own.windowOpen(&conversation{lastInboundAt: recent}) || own.windowOpen(&conversation{lastInboundAt: old}) || own.windowOpen(&conversation{}) || own.windowOpen(nil) {
		t.Error("the window of 24 hours is not respected")
	}
	own.compiled = &messaging.Channel{Limits: &messaging.Limits{}}
	if !own.windowOpen(&conversation{lastInboundAt: old}) {
		t.Error("a channel without window refused a reply")
	}
}

func TestOptOutsBlockByPurpose(t *testing.T) {
	if !fromEverything.blocks(transactional) || fromMarketing.blocks(transactional) || !fromMarketing.blocks(marketing) {
		t.Error("the scope of the opt-out is not respected")
	}
	for written, want := range map[string]string{" Ana@X.com ": "ana@x.com", "+55 (11) 99999-0000": "+5511999990000", "11999990000": "", "a@": ""} {
		if address, err := normalizeAddress(written); address != want || (err == nil) != (want != "") {
			t.Errorf("%q became %q, %v", written, address, err)
		}
	}
}

func TestReplySubjectKeepsOnePrefix(t *testing.T) {
	for subject, want := range map[string]string{"Pedido": "Re: Pedido", "RE: Pedido": "RE: Pedido"} {
		if shown := (&conversation{subject: &subject}).answerSubject(); *shown != want {
			t.Errorf("%q became %q", subject, *shown)
		}
	}
}

func TestReceivedAttachmentsAreTidied(t *testing.T) {
	name, file, wrong := strings.Repeat("n", 300), clock.NewID(), "x"
	given := []messaging.Attachment{{Kind: "voice", Filename: &name, FileID: &file}, {Kind: "macro", FileID: &wrong}}
	found := attachmentsFrom("m", given)
	if found[0].kind != "voice" || utf8.RuneCountInString(*found[0].filename) != longestFilename || *found[0].fileID != file || found[1].kind != "document" || found[1].fileID != nil {
		t.Errorf("attachments %+v %+v", found[0], found[1])
	}
}

func TestReachCoversItsTeams(t *testing.T) {
	own := &reach{userID: "me", teams: []string{"a"}}
	if !own.covers([]string{"b", "a"}) || own.covers([]string{"b"}) || own.covers(nil) || !(&reach{everything: true}).covers(nil) {
		t.Error("the reach does not follow the teams of the channel")
	}
}
