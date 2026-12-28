package console

import (
	"context"
	"net/http"

	"aphel/httpapi"
	"aphel/system"
)

func updating(run func(ctx context.Context, actor string) (*system.UpdateStatus, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(run(r.Context(), signedIn(r).operator.Email))
	}
}

func mountUpdates(r *httpapi.Group) {
	r.Get("/updates", updating(func(ctx context.Context, _ string) (*system.UpdateStatus, error) {
		return system.UpdatesInstalled(ctx)
	}))
	r.Post("/updates/check", updating(system.CheckUpdates))
	r.Post("/updates/prepare", updating(system.PrepareUpdate))
	r.Post("/updates/apply", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[system.ApplyUpdate](w, r)
		if err != nil {
			return err
		}
		return updating(request.Run)(w, r)
	})
}
