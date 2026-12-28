package preferences

import (
	"net/http"

	"aphel/httpapi"
	"aphel/payload"
)

type keybindingsBody struct {
	_ payload.Strict

	Keybindings Keybindings `json:"keybindings"`
}

type keybindingsAnswer struct {
	Keybindings Keybindings `json:"keybindings"`
}

type interfaceBody struct {
	_ payload.Strict

	Interface payload.Optional[string] `json:"ui_plugin"`
}

type interfaceAnswer struct {
	Interface *string `json:"ui_plugin"`
}

func Mount(r *httpapi.Group) {
	r.Get("/preferences", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(current(r.Context()))
	})
	r.Patch("/preferences", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[update](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(save(r.Context(), body))
	})
	r.Put("/organization/keybindings", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[keybindingsBody](w, r)
		if err != nil {
			return err
		}
		saved, err := saveDefaultKeybindings(r.Context(), body.Keybindings)
		return httpapi.Respond(w, http.StatusOK)(keybindingsAnswer{saved}, err)
	})
	r.Put("/organization/ui-plugin", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[interfaceBody](w, r)
		if err != nil {
			return err
		}
		err = saveDefaultInterface(r.Context(), body.Interface.Value)
		return httpapi.Respond(w, http.StatusOK)(interfaceAnswer{body.Interface.Value}, err)
	})
}
