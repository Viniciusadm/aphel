package settings

import (
	"bytes"
	"net/http"

	"aphel/httpapi"
	"aphel/organization"
)

func Mount(r *httpapi.Group) {
	r.Get("/organization", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(currentProfile(r.Context()))
	})
	r.Patch("/organization", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[profileUpdate](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateProfile(r.Context(), body))
	})
	r.Get("/organization/settings", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(current(r.Context()))
	})
	r.Patch("/organization/settings", updateSettings)
	r.Post("/organization/settings/storage/test", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[storageTest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(testStorage(r.Context(), body))
	})
	r.Open(http.MethodGet, "/public/brand", publicBrand)
	r.Open(http.MethodGet, "/public/brand/{image}", brandImage)
	r.Open(http.MethodGet, "/public/brand/icon/{size}", brandIcon)
}

func updateSettings(w http.ResponseWriter, r *http.Request) error {
	body, err := httpapi.Body[configUpdate](w, r)
	if err != nil {
		return err
	}
	saved, err := update(r.Context(), body)
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(show(r.Context(), saved))
}

func publicBrand(w http.ResponseWriter, r *http.Request) error {
	config, err := organization.Configuration(r.Context())
	if err != nil {
		return err
	}
	return httpapi.Answer(w, http.StatusOK, config.Profile.Brand)
}

func brandIcon(w http.ResponseWriter, r *http.Request) error {
	size, err := httpapi.PathNumber(r, "size")
	if err != nil {
		return err
	}
	drawn, err := icon(r.Context(), size)
	if err != nil {
		return err
	}
	sendImage(w, r, "image/png", int64(len(drawn)), bytes.NewReader(drawn))
	return nil
}
