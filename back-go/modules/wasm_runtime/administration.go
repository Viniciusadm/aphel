package wasm_runtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"aphel/access"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/pack"
	"aphel/modules/wasm_runtime/setup"
	"aphel/modules/wasm_runtime/store"
	"aphel/tenant"
)

const formExtra = 1 << 20

type consentQuery struct {
	Conflicts  bool    `query:"acknowledge_conflicts,default"`
	WebVersion *string `query:"acknowledge_web_version"`
}

func (q *consentQuery) consent() setup.Consent { return setup.Consent(*q) }

type installQuery struct {
	DryRun     bool    `query:"dry_run,default"`
	Conflicts  bool    `query:"acknowledge_conflicts,default"`
	WebVersion *string `query:"acknowledge_web_version"`
}

type uninstallQuery struct {
	Purge bool `query:"purge,default"`
}

func managed(ctx context.Context) error {
	if err := access.Require(ctx, access.SystemManage); err != nil {
		return err
	}
	return setup.ManagementAllowed(ctx)
}

func administrationRoutes(r *httpapi.Group) {
	r.Get("/wasm-runtime", administrators(listPlugins))
	r.Post("/wasm-runtime", installFrom(bundle.LargestBytes, setup.InstallPackage))
	r.Get("/wasm-runtime/packs", administrators(setup.Packs))
	r.Post("/wasm-runtime/packs", installFrom(pack.LargestBytes, setup.InstallPack))
	r.Get("/wasm-runtime/host-catalog", administrators(hostCatalog))
	r.Get("/wasm-runtime/readiness", administrators(func(ctx context.Context) (catalog.Readiness, error) { return catalog.Ready(ctx), nil }))
	r.Get("/wasm-runtime/managed-records", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(managedPolicies(r.Context()))
	})
	r.Delete("/wasm-runtime/{key}", uninstall)
	r.Post("/wasm-runtime/{key}/enable", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[consentQuery](r)
		if err != nil {
			return err
		}
		return toggle(w, r, true, query.consent())
	})
	r.Post("/wasm-runtime/{key}/disable", func(w http.ResponseWriter, r *http.Request) error {
		return toggle(w, r, false, setup.Consent{})
	})
	r.Get("/wasm-runtime/{key}/settings", readSettings)
	r.Put("/wasm-runtime/{key}/settings", saveSettings)
	r.Post("/wasm-runtime/{key}/grants", func(w http.ResponseWriter, r *http.Request) error {
		if err := managed(r.Context()); err != nil {
			return err
		}
		return described(w, r)(setup.ReapplyGrants(r.Context(), r.PathValue("key")))
	})
	r.Get("/wasm-runtime/{key}/changes", listChanges)
	r.Get("/wasm-runtime/{key}/changes/stream", streamChanges)
}

func administrators[T any](read func(context.Context) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), access.SystemManage); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(read(r.Context()))
	}
}

func listPlugins(ctx context.Context) ([]setup.View, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	installed, err := store.List(ctx, db)
	if err != nil {
		return nil, err
	}
	return setup.Describe(ctx, installed...)
}

func described(w http.ResponseWriter, r *http.Request) func(*store.Installed, error) error {
	return func(plugin *store.Installed, err error) error {
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(setup.DescribeOne(r.Context(), plugin))
	}
}

func installFrom(largest int64, install func(context.Context, *setup.Request) (*setup.Outcome, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[installQuery](r)
		if err != nil {
			return err
		}
		if err := managed(r.Context()); err != nil {
			return err
		}
		r.Body = http.MaxBytesReader(w, r.Body, largest+formExtra)
		wanted, err := readPackage(r)
		if err != nil {
			return err
		}
		wanted.DryRun, wanted.Consent = query.DryRun, setup.Consent{Conflicts: query.Conflicts, WebVersion: query.WebVersion}
		done, err := install(r.Context(), wanted)
		if err != nil {
			return err
		}
		return httpapi.Answer(w, done.Status, done.Body)
	}
}

func readPackage(r *http.Request) (*setup.Request, error) {
	refuse := func(message string) error { return fault.New(fault.Validation, "", message) }
	parts, err := files.FormParts(r)
	if err != nil {
		return nil, refuse("send the package as multipart/form-data")
	}
	wanted := &setup.Request{}
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, refuse("the form could not be read")
		}
		switch part.FormName() {
		case "package":
			if wanted.Content, err = io.ReadAll(part); err != nil {
				return nil, refuse("the package could not be read")
			}
		case "role_presets":
			text, err := io.ReadAll(part)
			if err != nil {
				return nil, refuse("the role presets could not be read")
			}
			wanted.Presets = append(wanted.Presets, keysIn(string(text))...)
		}
	}
	if wanted.Content == nil {
		return nil, fault.Field("invalid form", "package", "is required")
	}
	return wanted, nil
}

func keysIn(text string) (keys []string) {
	for key := range strings.SplitSeq(text, ",") {
		if key = strings.TrimSpace(key); key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}

func uninstall(w http.ResponseWriter, r *http.Request) error {
	query, err := httpapi.Query[uninstallQuery](r)
	if err != nil {
		return err
	}
	if err := managed(r.Context()); err != nil {
		return err
	}
	return httpapi.Done(w, setup.Uninstall(r.Context(), r.PathValue("key"), query.Purge))
}

func toggle(w http.ResponseWriter, r *http.Request, enabled bool, consent setup.Consent) error {
	if err := managed(r.Context()); err != nil {
		return err
	}
	return described(w, r)(setup.Toggle(r.Context(), r.PathValue("key"), enabled, consent))
}

func configurable(ctx context.Context, key string) (*store.Installed, error) {
	plugin, err := setup.Installed(ctx, key)
	if err != nil {
		return nil, err
	}
	return plugin, setup.SettingsAccess(ctx, plugin)
}

func readSettings(w http.ResponseWriter, r *http.Request) error {
	plugin, err := configurable(r.Context(), r.PathValue("key"))
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(setup.Settings(r.Context(), plugin))
}

func saveSettings(w http.ResponseWriter, r *http.Request) error {
	values, err := httpapi.Body[map[string]any](w, r)
	if err != nil {
		return err
	}
	plugin, err := configurable(r.Context(), r.PathValue("key"))
	if err != nil {
		return err
	}
	if err := setup.ManagementAllowed(r.Context()); err != nil {
		return err
	}
	return described(w, r)(setup.Configure(r.Context(), plugin, values))
}

func settingValues(written map[string]json.RawMessage) (map[string]any, error) {
	values := make(map[string]any, len(written))
	for key, content := range written {
		var value any
		if err := json.Unmarshal(content, &value); err != nil {
			return nil, fault.Field("invalid plugin settings", key, "must be valid JSON")
		}
		values[key] = value
	}
	return values, nil
}
