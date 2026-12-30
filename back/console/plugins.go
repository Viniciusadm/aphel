package console

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"aphel/fault"
	"aphel/httpapi"
	"aphel/modadmin"
	"aphel/tenancy"
)

const largestPackage = 51 << 20

type installQuery struct {
	DryRun                bool    `query:"dry_run"`
	AcknowledgeConflicts  bool    `query:"acknowledge_conflicts"`
	AcknowledgeWebVersion *string `query:"acknowledge_web_version"`
}

type toggleQuery struct {
	AcknowledgeConflicts  bool    `query:"acknowledge_conflicts"`
	AcknowledgeWebVersion *string `query:"acknowledge_web_version"`
}

type uninstallQuery struct {
	Purge bool `query:"purge"`
}

func managed[T any](work func(plugins modadmin.PluginManager, ctx context.Context, key string) (T, error)) func(context.Context, string) (T, error) {
	return func(ctx context.Context, key string) (found T, err error) {
		plugins, err := modadmin.Plugins(ctx)
		if err != nil {
			return found, err
		}
		return work(plugins, ctx, key)
	}
}

func onPlugin(c *Console, action string, work func(plugins modadmin.PluginManager, ctx context.Context, key string) (any, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(inTenant(c, r, action, "plugin", managed(work)))
	}
}

func (c *Console) mountPlugins(r *httpapi.Group) {
	r.Get("/tenants/{slug}/plugins", onPlugin(c, "", func(plugins modadmin.PluginManager, ctx context.Context, _ string) (any, error) {
		return plugins.Plugins(ctx)
	}))
	r.Get("/tenants/{slug}/plugins/readiness", onPlugin(c, "", func(plugins modadmin.PluginManager, ctx context.Context, _ string) (any, error) {
		return plugins.Readiness(ctx)
	}))
	r.Post("/tenants/{slug}/plugins", c.installing("tenant.plugin_installed", "plugin", modadmin.PluginManager.InstallPlugin))
	r.Post("/tenants/{slug}/plugins/packs", c.installing("tenant.plugin_pack_installed", "pack", modadmin.PluginManager.InstallPack))
	r.Post("/tenants/{slug}/plugins/{key}/grants", onPlugin(c, "tenant.plugin_grants_reapplied", modadmin.PluginManager.ReapplyGrants))
	r.Post("/tenants/{slug}/plugins/{key}/enable", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[toggleQuery](r)
		if err != nil {
			return err
		}
		return c.toggling("tenant.plugin_enabled", modadmin.PluginToggle{
			Enabled: true, AcknowledgeConflicts: query.AcknowledgeConflicts, AcknowledgeWebVersion: query.AcknowledgeWebVersion,
		})(w, r)
	})
	r.Post("/tenants/{slug}/plugins/{key}/disable", c.toggling("tenant.plugin_disabled", modadmin.PluginToggle{}))
	r.Get("/tenants/{slug}/plugins/{key}/settings", onPlugin(c, "", modadmin.PluginManager.PluginSettings))
	r.Put("/tenants/{slug}/plugins/{key}/settings", func(w http.ResponseWriter, r *http.Request) error {
		values, err := httpapi.Body[map[string]json.RawMessage](w, r)
		if err != nil {
			return err
		}
		return onPlugin(c, "tenant.plugin_settings_updated", func(plugins modadmin.PluginManager, ctx context.Context, key string) (any, error) {
			return plugins.ConfigurePlugin(ctx, key, values)
		})(w, r)
	})
	r.Delete("/tenants/{slug}/plugins/{key}", c.uninstall)
}

func (c *Console) toggling(action string, wanted modadmin.PluginToggle) httpapi.Handler {
	return onPlugin(c, action, func(plugins modadmin.PluginManager, ctx context.Context, key string) (any, error) {
		return plugins.TogglePlugin(ctx, key, wanted)
	})
}

func (c *Console) uninstall(w http.ResponseWriter, r *http.Request) error {
	query, err := httpapi.Query[uninstallQuery](r)
	if err != nil {
		return err
	}
	one, err := c.Control.Require(r.Context(), r.PathValue("slug"))
	if err != nil {
		return err
	}
	key := r.PathValue("key")
	err = c.within(r.Context(), one, func(ctx context.Context) error {
		plugins, err := modadmin.Plugins(ctx)
		if err != nil {
			return err
		}
		return plugins.UninstallPlugin(ctx, key, query.Purge)
	})
	if err != nil {
		return err
	}
	c.Control.Audit(r.Context(), c.actor(r), "tenant.plugin_uninstalled", one,
		tenancy.Details{"slug": one.Slug, "plugin": key, "purge": query.Purge})
	return httpapi.Empty(w)
}

type installation func(modadmin.PluginManager, context.Context, modadmin.PluginPackage) (*modadmin.InstalledPlugin, error)

func (c *Console) installing(action, subject string, install installation) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[installQuery](r)
		if err != nil {
			return err
		}
		wanted, err := readPackage(w, r)
		if err != nil {
			return err
		}
		wanted.DryRun, wanted.AcknowledgeConflicts = query.DryRun, query.AcknowledgeConflicts
		wanted.AcknowledgeWebVersion = query.AcknowledgeWebVersion
		one, err := c.Control.Require(r.Context(), r.PathValue("slug"))
		if err != nil {
			return err
		}
		var done *modadmin.InstalledPlugin
		err = c.within(r.Context(), one, func(ctx context.Context) error {
			plugins, err := modadmin.Plugins(ctx)
			if err == nil {
				done, err = install(plugins, ctx, wanted)
			}
			return err
		})
		if err != nil {
			return err
		}
		if done.Installed {
			c.Control.Audit(r.Context(), c.actor(r), action, one,
				tenancy.Details{"slug": one.Slug, subject: done.Key, "version": done.Version})
		}
		return httpapi.Answer(w, done.Status, done.Body)
	}
}

func readPackage(w http.ResponseWriter, r *http.Request) (wanted modadmin.PluginPackage, err error) {
	r.Body = http.MaxBytesReader(w, r.Body, largestPackage)
	err = eachPart(r, "send the package as multipart/form-data", func(name string, content io.Reader) error {
		switch name {
		case "package":
			if wanted.Content, err = io.ReadAll(content); err != nil {
				return fault.New(fault.Validation, "", "the package could not be read")
			}
		case "role_presets":
			text, err := io.ReadAll(content)
			if err != nil {
				return fault.New(fault.Validation, "", "the role presets could not be read")
			}
			for key := range strings.SplitSeq(string(text), ",") {
				if key = strings.TrimSpace(key); key != "" {
					wanted.RolePresets = append(wanted.RolePresets, key)
				}
			}
		}
		return nil
	})
	if err == nil && wanted.Content == nil {
		err = fault.Field("invalid form", "package", "is required")
	}
	return wanted, err
}
