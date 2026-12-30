package channels

import (
	"context"
	"encoding/json"
	"testing"

	"aphel/contracts/messaging"
	"aphel/contracts/party"
	"aphel/module"
)

func TestPluginChannelFollowsItsDefinition(t *testing.T) {
	contribution := &module.Contribution{Name: "zap", Source: "pack", Data: json.RawMessage(`{"family":"whatsapp","reply_window_seconds":60,"webhook_path":"/in/{channel_id}",
		"fields":[{"key":"region","input_type":"select","required":true,"label":{},"hint":{},"options":[{"value":"br","label":{}}]}]}`)}
	channel := fromPlugin(context.Background(), contribution)
	if channel == nil || channel.Key() != "zap" || channel.ContactKind != party.Phone || channel.MaxBody() != 4096 || channel.Window().Seconds != 60 {
		t.Fatalf("%+v", channel)
	}
	if address := channel.WebhookURL("https://a.b", "7"); address != "https://a.b/api/v1/public/p/pack/in/7" {
		t.Error(address)
	}
	if _, problems := channel.Check(map[string]any{"region": " us "}); len(problems) != 1 || problems[0].Message != "escolha uma das opções" {
		t.Errorf("%+v", problems)
	}
	if values, problems := channel.Check(nil); len(problems) != 1 || values["region"] != nil {
		t.Errorf("%+v %+v", values, problems)
	}
	if messaging.FamilyLimits(messaging.WhatsApp).Window.Seconds != 86_400 {
		t.Error("one channel changed the window of the family")
	}
	if fromPlugin(context.Background(), &module.Contribution{Name: "bad", Data: json.RawMessage(`{"fields":1}`)}) != nil {
		t.Error("an invalid definition became a channel")
	}
}
