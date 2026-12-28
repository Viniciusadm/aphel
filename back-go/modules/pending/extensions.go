package pending

import (
	"encoding/json"

	"aphel/fault"
)

type settingsDefault struct{ key, value string }

func (d settingsDefault) Default() (string, any) { return d.key, json.RawMessage(d.value) }

func (settingsDefault) Check(map[string]any) []fault.Violation { return nil }

var webhookSettings = settingsDefault{"webhooks", `{"disable_after_failures":15,"require_https":false,"retention_days":30,"timeout_secs":10}`}
