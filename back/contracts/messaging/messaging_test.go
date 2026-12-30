package messaging

import (
	"encoding/json"
	"testing"
)

func TestLongerSenderRulesWin(t *testing.T) {
	rules := SenderRules{Blocked: []string{"@shop.com", "bad@mail.com"}, Allowed: []string{"ana@shop.com"}}
	for sender, blocked := range map[string]bool{"news@shop.com": true, " ANA@shop.com": false, "bad@mail.com": true, "good@mail.com": false} {
		if rules.Blocks(sender) != blocked {
			t.Error(sender)
		}
	}
}

func TestContentIsWrittenByType(t *testing.T) {
	for expected, content := range map[string]Content{
		`{"type":"text"}`: {},
		`{"file_id":"1","filename":null,"kind":"image","type":"media"}`:              {Type: MediaContent, Kind: "image", FileID: "1"},
		`{"language":"pt_BR","name":"oi","parameters":[],"type":"template"}`:         {Type: TemplateContent, Name: "oi", Language: "pt_BR"},
		`{"options":[{"id":"1","title":"Sim","description":null}],"type":"buttons"}`: {Type: ButtonsContent, Options: []ChoiceOption{{ID: "1", Title: "Sim"}}},
	} {
		if written, err := json.Marshal(content); err != nil || string(written) != expected {
			t.Errorf("%s, %v", written, err)
		}
	}
}
