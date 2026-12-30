package console

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/installer"
	"aphel/tenancy"
)

const (
	blank      creationMode = "blank"
	configured creationMode = "configured"

	longestTenantName = 140
)

type creationMode string

func (creationMode) Choices() []string { return []string{string(blank), string(configured)} }

type createMode struct {
	Mode creationMode `json:"mode"`
}

type blankTenant struct {
	Host string `json:"host"`
}

type configuredTenant struct {
	Slug      string   `json:"slug"`
	Name      string   `json:"name"`
	Host      string   `json:"host"`
	Admin     string   `json:"admin_name"`
	Email     string   `json:"admin_email"`
	Password  string   `json:"admin_password"`
	Blueprint *string  `json:"blueprint"`
	Modules   []string `json:"modules,default"`
	Timezone  string   `json:"timezone"`
	Currency  string   `json:"currency"`
	Locale    string   `json:"locale"`
}

type hostBody struct {
	Host string `json:"host"`
}

type featuresBody struct {
	Plugins bool `json:"plugin_management"`
}

type deletionBody struct {
	Confirm string `json:"confirm"`
	Export  bool   `json:"export"`
}

type changing func(ctx context.Context, actor tenancy.Actor, slug string) error

func (c *Console) mountTenants(r *httpapi.Group) {
	r.Get("/tenants", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(c.Control.List(r.Context()))
	})
	r.Get("/tenants/{slug}", func(w http.ResponseWriter, r *http.Request) error { return c.show(w, r, http.StatusOK) })
	r.Post("/tenants", c.create)
	r.Delete("/tenants/{slug}", c.delete)
	r.Post("/tenants/{slug}/suspend", c.changed(http.StatusOK, c.Control.Suspend))
	r.Post("/tenants/{slug}/resume", c.changed(http.StatusOK, c.Control.Resume))
	r.Put("/tenants/{slug}/features", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[featuresBody](w, r)
		if err != nil {
			return err
		}
		return c.changed(http.StatusOK, func(ctx context.Context, actor tenancy.Actor, slug string) error {
			return c.Control.AllowPlugins(ctx, actor, slug, request.Plugins)
		})(w, r)
	})
	r.Post("/tenants/{slug}/hosts", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[hostBody](w, r)
		if err != nil {
			return err
		}
		return c.changed(http.StatusCreated, func(ctx context.Context, actor tenancy.Actor, slug string) error {
			return c.Control.AddHost(ctx, actor, slug, request.Host)
		})(w, r)
	})
	r.Delete("/tenants/{slug}/hosts/{host}", c.hostChanged(c.Control.RemoveHost))
	r.Post("/tenants/{slug}/hosts/{host}/primary", c.hostChanged(c.Control.SetPrimaryHost))
	r.Get("/tenants/{slug}/health", c.health)
	r.Get("/catalog", func(w http.ResponseWriter, _ *http.Request) error {
		return httpapi.Answer(w, http.StatusOK, c.catalog())
	})
	r.Get("/audit", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		entries, total, err := c.Control.AuditPage(r.Context(), page.Size, page.Offset())
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, entries)
	})
}

func (c *Console) show(w http.ResponseWriter, r *http.Request, status int) error {
	return httpapi.Respond(w, status)(c.Control.Summary(r.Context(), r.PathValue("slug")))
}

func (c *Console) changed(status int, change changing) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := change(r.Context(), c.actor(r), r.PathValue("slug")); err != nil {
			return err
		}
		c.refresh(r.Context())
		return c.show(w, r, status)
	}
}

func (c *Console) hostChanged(change func(ctx context.Context, actor tenancy.Actor, slug, host string) error) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return c.changed(http.StatusOK, func(ctx context.Context, actor tenancy.Actor, slug string) error {
			return change(ctx, actor, slug, r.PathValue("host"))
		})(w, r)
	}
}

func (b blankTenant) registration() (tenancy.Registration, error) {
	host, valid := tenancy.NormalizeHost(b.Host)
	if !valid {
		return tenancy.Registration{}, fault.New(fault.Validation, "tenant_host_invalid", "invalid host")
	}
	slug := strings.ReplaceAll(clock.NewID(), "-", "")
	return tenancy.Registration{Slug: slug, Name: host[:min(len(host), longestTenantName)], Hosts: []string{host}}, nil
}

func (t *configuredTenant) installation() *installer.Request {
	request := &installer.Request{
		Organization: t.Name, Timezone: t.Timezone, Currency: t.Currency, Locale: t.Locale,
		AdminName: t.Admin, AdminEmail: t.Email, Password: t.Password, Modules: t.Modules,
	}
	if host, valid := tenancy.NormalizeHost(t.Host); valid {
		address := "https://" + host
		request.BaseURL = &address
	}
	if t.Blueprint != nil && *t.Blueprint != "" {
		var business any = map[string]any{"business_type": *t.Blueprint}
		request.Business = &business
	}
	return request
}

func (c *Console) create(w http.ResponseWriter, r *http.Request) error {
	wanted, install, err := c.readTenant(w, r)
	if err != nil {
		return err
	}
	one, err := c.Control.Register(r.Context(), c.actor(r), wanted)
	if err != nil {
		return err
	}
	answer, err := c.Control.Summary(r.Context(), one.Slug)
	background := context.WithoutCancel(r.Context())
	go func() {
		if err := c.Control.Provision(background, one, install); err != nil {
			slog.ErrorContext(background, "tenant provisioning failed", "tenant", one.Slug, "error", err)
		}
		c.refresh(background)
	}()
	return httpapi.Respond(w, http.StatusAccepted)(answer, err)
}

func (c *Console) delete(w http.ResponseWriter, r *http.Request) error {
	request, err := httpapi.Body[deletionBody](w, r)
	if err != nil {
		return err
	}
	slug, actor, export := r.PathValue("slug"), c.actor(r), ""
	if strings.TrimSpace(request.Confirm) != slug {
		return fault.New(fault.Validation, "tenant_deletion_unconfirmed", "type the tenant slug to confirm the deletion")
	}
	if request.Export {
		export = c.Control.ExportPath(slug)
	}
	one, err := c.Control.BeginDeletion(r.Context(), actor, slug, export)
	if err != nil {
		return err
	}
	c.refresh(r.Context())
	answer, err := c.Control.Summary(r.Context(), slug)
	background := context.WithoutCancel(r.Context())
	go func() {
		removed, err := c.Control.Delete(background, actor, one, export)
		if err != nil {
			slog.ErrorContext(background, "tenant deletion failed", "tenant", slug, "error", err)
		} else {
			slog.InfoContext(background, "tenant deleted", "tenant", slug, "removed", removed)
		}
		c.refresh(background)
	}()
	return httpapi.Respond(w, http.StatusAccepted)(answer, err)
}
