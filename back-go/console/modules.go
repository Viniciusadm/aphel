package console

import (
	"context"
	"net/http"

	"aphel/httpapi"
	"aphel/modadmin"
	"aphel/tenancy"
)

func inTenant[T any](c *Console, r *http.Request, action, subject string, work func(ctx context.Context, key string) (T, error)) (T, error) {
	var found T
	one, err := c.Control.Require(r.Context(), r.PathValue("slug"))
	if err != nil {
		return found, err
	}
	key := r.PathValue("key")
	err = c.within(r.Context(), one, func(ctx context.Context) (err error) {
		found, err = work(ctx, key)
		return err
	})
	if err == nil && action != "" {
		c.Control.Audit(r.Context(), c.actor(r), action, one, tenancy.Details{"slug": one.Slug, subject: key})
	}
	return found, err
}

func onModule[T any](c *Console, action string, work func(ctx context.Context, key string) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(inTenant(c, r, action, "module", work))
	}
}

func (c *Console) mountModules(r *httpapi.Group) {
	r.Get("/tenants/{slug}/modules", onModule(c, "", func(ctx context.Context, _ string) ([]*modadmin.View, error) {
		return modadmin.List(ctx)
	}))
	r.Post("/tenants/{slug}/modules/{key}/enable", onModule(c, "tenant.module_enabled", modadmin.Enable))
	r.Post("/tenants/{slug}/modules/{key}/disable", onModule(c, "tenant.module_disabled", modadmin.Disable))
	r.Post("/tenants/{slug}/modules/{key}/data-export", onModule(c, "tenant.module_data_exported", modadmin.ExportData))
	r.Put("/tenants/{slug}/modules/{key}/settings", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[modadmin.SettingsRequest](w, r)
		if err != nil {
			return err
		}
		return onModule(c, "tenant.module_settings_updated", func(ctx context.Context, key string) (*modadmin.View, error) {
			return modadmin.Configure(ctx, key, request.Settings)
		})(w, r)
	})
	r.Post("/tenants/{slug}/modules/{key}/data-purge", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[modadmin.PurgeRequest](w, r)
		if err != nil {
			return err
		}
		return onModule(c, "tenant.module_data_purged", func(ctx context.Context, key string) (*modadmin.View, error) {
			return modadmin.PurgeData(ctx, key, request.Confirm)
		})(w, r)
	})
}
