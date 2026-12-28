package notifications

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestDefinitionsDecideChannelsAndDefaults(t *testing.T) {
	usual := Definition{Kind: "task_due", PushByDefault: true}
	if !slices.Equal(usual.Available(), Channels) {
		t.Error(usual.Available())
	}
	if !usual.Default(InApp) || usual.Default(Email) || !usual.Default(Push) || usual.Default(Message) {
		t.Error("defaults of an usual kind")
	}
	mailed := Definition{Kind: "daily_digest", Channels: []Channel{Email}, EmailByDefault: true}
	if mailed.Supports(InApp) || mailed.Supports(Message) || !mailed.Default(Email) {
		t.Error("a kind sent only by e-mail")
	}
}

func TestPayloadText(t *testing.T) {
	payload := json.RawMessage(`{"a":"x","b":1}`)
	if PayloadText(payload, "a") != "x" || PayloadText(payload, "b") != "" || PayloadText(nil, "a") != "" {
		t.Error("payload text")
	}
}
