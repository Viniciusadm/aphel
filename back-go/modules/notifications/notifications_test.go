package notifications

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aphel/change"
	"aphel/contracts/notifications"
	"aphel/mail"
)

const (
	first  = "01900000-0000-7000-8000-000000000001"
	second = "01900000-0000-7000-8000-000000000002"
)

func TestCursorComesBack(t *testing.T) {
	written := cursor{time.UnixMicro(1737384600000001).UTC(), first}
	read, valid := decodeCursor(written.encode())
	if !valid || !read.moment.Equal(written.moment) || read.id != first {
		t.Error(read, valid)
	}
	for _, broken := range []string{"zz", "3132", strings.Repeat("ab", 200)} {
		if _, valid := decodeCursor(broken); valid {
			t.Error(broken)
		}
	}
}

func TestPreferencesAreCheckedAgainstTheKinds(t *testing.T) {
	kinds := []notifications.Definition{{Kind: "task_due", EmailByDefault: true}}
	chosen, err := Preferences{[]Preference{{" task_due ", "email", false}}}.check(kinds)
	if err != nil || chosen.enabled(&kinds[0], notifications.Email) || !chosen.enabled(&kinds[0], notifications.InApp) {
		t.Error(chosen, err)
	}
	if !(choices{}).enabled(&kinds[0], notifications.Email) {
		t.Error("the default of the kind was not used")
	}
	if _, err := (Preferences{[]Preference{{"nope", "email", true}}}).check(kinds); err == nil {
		t.Error("an unknown kind was accepted")
	}
}

func TestAutomationMessagesReachEachPersonOnce(t *testing.T) {
	event := &change.Event{ID: "e", Type: "automation.message", Payload: json.RawMessage(`{"channel":"email","title":"T","body":"B","run_id":"r","recipients":["` + first + `","` + first + `","x",3,"` + second + `"]}`)}
	intents := automationIntents(event)
	if len(intents) != 2 || intents[0].Kind != notifications.AutomationEmail || intents[1].Recipient != second || intents[0].DedupeKey != "event:e:automation_email" {
		t.Errorf("%+v", intents)
	}
	event.Type, event.Payload = automationSkipped, json.RawMessage(`{"name":"N","automation_id":"a","recipients":["`+first+`"]}`)
	if intents = automationIntents(event); len(intents) != 1 || intents[0].Title != "N" || *intents[0].Link != "/settings/automations/a" || len(intents[0].Data) != 5 {
		t.Errorf("%+v", intents)
	}
}

func TestPushContentIsShortAndSafe(t *testing.T) {
	outside, body := "//evil", strings.Repeat("b", 200)
	content := contentOf(&notifications.View{ID: "n", Title: strings.Repeat("é", 121), Body: &body, Link: &outside})
	if content.URL != "/" || content.Title != strings.Repeat("é", 119)+"…" || len([]rune(*content.Body)) != 180 {
		t.Errorf("%+v", content)
	}
}

func TestDigestCountsWhatIsLeft(t *testing.T) {
	title, body := renderDigest(&notifications.Digest{Count: 22, Lines: []string{"a"}, More: 2}, mail.Portuguese)
	if title != "22 tarefas para hoje" || body != "a\ne mais 2" {
		t.Error(title, body)
	}
	if title, _ := renderDigest(&notifications.Digest{Count: 1}, mail.English); title != "1 task for today" {
		t.Error(title)
	}
}

func TestLetterEscapesTheTitle(t *testing.T) {
	words := &wording{view: &notifications.View{Kind: notifications.AutomationMessage, Title: "<b>"}, texts: []*notifications.Texts{{}}}
	message, err := letter{Subject: words.headline(), Lines: words.lines(), Link: words.path()}.message("a@b.c")
	if err != nil || message.Subject != "<b>" || !strings.Contains(message.HTML, "&lt;b&gt;") || words.lines() != nil {
		t.Error(message, err)
	}
}
