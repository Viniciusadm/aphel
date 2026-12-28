package pending

import (
	"encoding/json"
	"net/http"

	"aphel/fault"
)

type unwrittenSite struct{}

func (unwrittenSite) Serve(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNotFound)
}

func (unwrittenSite) ServeReserved(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNotFound)
}

type settingsDefault struct{ key, value string }

func (d settingsDefault) Default() (string, any) { return d.key, json.RawMessage(d.value) }

func (settingsDefault) Check(map[string]any) []fault.Violation { return nil }

var (
	siteSettings    = settingsDefault{"site", `{"accounts":false,"footer":{"contact":{"address":null,"email":null,"phone":null,"whatsapp":null},"credit":true,"layout":"theme","links":[],"social":[],"text":null},"header":{"align":"theme","cta":null},"home":null,"indexing":true,"languages":[],"link_people":false,"navigation":[],"people_owner":null,"scrollbar":"default","tagline":null,"theme":null,"translations":{}}`}
	webhookSettings = settingsDefault{"webhooks", `{"disable_after_failures":15,"require_https":false,"retention_days":30,"timeout_secs":10}`}
)
