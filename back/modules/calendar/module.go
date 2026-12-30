package calendar

import (
	"context"
	"net/http"
	"slices"

	"aphel/access"
	"aphel/contracts/calendar"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
)

const canRead access.Permission = "calendar.read"

var Module = module.Module{
	Key:         "calendar",
	Name:        "Calendar",
	Description: "Calendar entries contributed by enabled record owners",
	Contracts:   []module.Contract{calendar.Contract},
	Permissions: []access.Definition{{Permission: canRead, Roles: []string{"admin", "manager", "member"}}},
	Routes:      routes,
}

type rescheduleRequest struct {
	_     payload.Strict
	DueAt string `json:"due_at"`
}

func routes(r *httpapi.Group) {
	r.Get("/calendar", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[calendar.Query](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(show(r.Context(), &wanted))
	})
	r.Patch("/calendar/{source}/{id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[rescheduleRequest](w, r)
		if err != nil {
			return err
		}
		source, err := sourceNamed(r.Context(), r.PathValue("source"))
		if err != nil {
			return err
		}
		return httpapi.Done(w, source.Reschedule(r.Context(), r.PathValue("id"), request.DueAt, expected))
	})
}

func sourceNamed(ctx context.Context, key string) (*calendar.Source, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	sources, err := module.Extensions[*calendar.Source](ctx)
	if err != nil {
		return nil, err
	}
	position := slices.IndexFunc(sources, func(source *calendar.Source) bool { return source.Key == key })
	if position < 0 {
		return nil, fault.New(fault.NotFound, "", "calendar source not found")
	}
	return sources[position], nil
}
