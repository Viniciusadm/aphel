package system

import (
	"context"
	"net/http"
	"runtime"

	"aphel/access"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/migrate"
	"aphel/module"
	"aphel/tenant"
	"aphel/version"
)

type Installation struct {
	Version    string              `json:"version"`
	OS         string              `json:"os"`
	Arch       string              `json:"arch"`
	Readiness  *Readiness          `json:"readiness"`
	Heartbeats []Heartbeat         `json:"heartbeats"`
	Modules    []migrate.Inventory `json:"modules"`
}

type failedQuery struct {
	Kind *string `query:"kind"`
}

func Mount(r *httpapi.Group) {
	r.Get("/system/overview", answering(installation))
	r.Get("/system/migrations", answering(Migrations))
	r.Get("/system/failures", answering(Failures))
	r.Get("/system/jobs/stats", answering(Overview))
	r.Get("/system/jobs/failed", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		query, err := httpapi.Query[failedQuery](r)
		if err != nil {
			return err
		}
		kind := ""
		if query.Kind != nil {
			kind = *query.Kind
		}
		found, total, err := failedJobs(r.Context(), kind, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/system/jobs/{id}/retry", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, retryJob(r.Context(), r.PathValue("id")))
	})
	r.Delete("/system/jobs/{id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, discardJob(r.Context(), r.PathValue("id")))
	})
}

func answering[T any](find func(context.Context) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(find(r.Context()))
	}
}

func Architecture() string {
	if name, known := map[string]string{"amd64": "x86_64", "arm64": "aarch64", "386": "x86"}[runtime.GOARCH]; known {
		return name
	}
	return runtime.GOARCH
}

func installation(ctx context.Context) (*Installation, error) {
	db, err := administered(ctx)
	if err != nil {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	beats, err := Heartbeats(ctx, db)
	if err != nil {
		return nil, err
	}
	installed, err := migrate.Installed(ctx, db, app)
	if err != nil {
		return nil, err
	}
	return &Installation{version.Current, runtime.GOOS, Architecture(), CheckReadiness(ctx), append([]Heartbeat{}, beats...), installed}, nil
}

func Migrations(ctx context.Context) (*migrate.Status, error) {
	db, err := administered(ctx)
	if err != nil {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	return migrate.Inspect(ctx, db, app)
}

func MountUpdates(r *httpapi.Group, gate *identity.Gate) {
	r.Get("/system/updates", updating(gate, func(ctx context.Context, _ string) (*UpdateStatus, error) {
		if many(ctx) {
			return &UpdateStatus{ManagedByConsole: true, CurrentVersion: version.Current, History: []Operation{}}, nil
		}
		return UpdatesInstalled(ctx)
	}))
	r.Post("/system/updates/check", updating(gate, alone(CheckUpdates)))
	r.Post("/system/updates/prepare", updating(gate, alone(PrepareUpdate)))
	r.Post("/system/updates/apply", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[ApplyUpdate](w, r)
		if err != nil {
			return err
		}
		return updating(gate, alone(request.Run))(w, r)
	})
}

type updater func(ctx context.Context, actor string) (*UpdateStatus, error)

func many(ctx context.Context) bool {
	current, err := tenant.From(ctx)
	return err == nil && current.ID != ""
}

func alone(run updater) updater {
	return func(ctx context.Context, actor string) (*UpdateStatus, error) {
		if many(ctx) {
			return nil, fault.New(fault.Forbidden, "system_updates_console_only", "updates of a multi-tenant installation are managed from the operator console")
		}
		return run(ctx, actor)
	}
}

func updating(gate *identity.Gate, run updater) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), access.SystemManage); err != nil {
			return err
		}
		caller, err := gate.Caller(r)
		if err != nil {
			return err
		}
		if caller.Scope.Token != nil {
			return fault.New(fault.Forbidden, identity.CodeTokenNotAllowed, "system updates require a browser session")
		}
		return httpapi.Respond(w, http.StatusOK)(run(r.Context(), caller.User.Email))
	}
}
