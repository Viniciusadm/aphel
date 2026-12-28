package wasm_runtime

import (
	"context"
	"net/http"
	"path"
	"strings"

	"aphel/fault"
	"aphel/httpapi"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/setup"
	"aphel/modules/wasm_runtime/store"
	"aphel/preferences"
	"aphel/tenant"
)

const (
	coreInterface = "core"
	tagLength     = 12
	publicPolicy  = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; font-src 'self'; connect-src 'self'; " +
		"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
	forever = "public, max-age=31536000, immutable"
	forHour = "public, max-age=3600"
	noCache = "no-cache"
)

type webView struct {
	Key     string            `json:"key"`
	Name    string            `json:"name"`
	Version string            `json:"version"`
	Menu    manifest.Menu     `json:"menu"`
	Homes   map[string]string `json:"role_homes"`
	UI      bool              `json:"ui"`
	Entry   *string           `json:"entry"`
	Style   *string           `json:"style"`
	Slots   []string          `json:"slots,omitempty"`
}

type interfaceView struct {
	Key         string            `json:"key"`
	Label       string            `json:"label"`
	Description *string           `json:"description"`
	Screens     bool              `json:"has_screens"`
	Colors      bool              `json:"has_colors"`
	Preview     map[string]string `json:"preview"`
}

type webQuery struct {
	UI *string `query:"ui"`
}

func webRoutes(r *httpapi.Group) {
	r.Get("/ui-plugins", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(interfaces(r.Context()))
	})
	r.Open(http.MethodGet, "/public/ui/{file}", stylesheet)
	r.Open(http.MethodGet, "/public/wasm-runtime", listWeb)
	r.Open(http.MethodGet, "/public/wasm-runtime/{key}/{*path}", webAsset)
	outside := r.Under("")
	outside.Open(http.MethodGet, "/p/{key}", func(w http.ResponseWriter, r *http.Request) error {
		key := r.PathValue("key")
		if strings.ContainsFunc(key, func(letter rune) bool {
			return !(letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z' || letter >= '0' && letter <= '9' || letter == '_' || letter == '-')
		}) {
			return setup.NotFound(key)
		}
		w.Header().Set("Location", key+"/")
		w.WriteHeader(http.StatusPermanentRedirect)
		return nil
	})
	outside.Open(http.MethodGet, "/p/{key}/", publicApp)
	outside.Open(http.MethodGet, "/p/{key}/{*path}", publicApp)
}

func installedPlugins(ctx context.Context) ([]store.Installed, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return store.List(ctx, db)
}

func providesInterface(plugins []store.Installed, key *string) bool {
	if key == nil {
		return false
	}
	for index := range plugins {
		if known := &plugins[index]; known.Key == *key {
			return known.Enabled && known.Manifest.UI != nil
		}
	}
	return false
}

func chosenInterface(ctx context.Context, plugins []store.Installed, requested *string) (*string, error) {
	if requested != nil && *requested == coreInterface {
		return nil, nil
	}
	if providesInterface(plugins, requested) {
		return requested, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	chosen, err := preferences.DefaultInterface(ctx, db)
	if err != nil || !providesInterface(plugins, chosen) {
		return nil, err
	}
	return chosen, nil
}

func listWeb(w http.ResponseWriter, r *http.Request) error {
	query, err := httpapi.Query[webQuery](r)
	if err != nil {
		return err
	}
	plugins, err := installedPlugins(r.Context())
	if err != nil {
		return err
	}
	chosen, err := chosenInterface(r.Context(), plugins, query.UI)
	if err != nil {
		return err
	}
	listed := []webView{}
	for index := range plugins {
		plugin := &plugins[index]
		if !plugin.Enabled || plugin.Manifest.UI != nil && (chosen == nil || *chosen != plugin.Key) {
			continue
		}
		if view := webOf(plugin); view != nil {
			listed = append(listed, *view)
		}
	}
	if chosen != nil {
		w.Header().Set("X-Aphel-Ui-Plugin", *chosen)
	}
	return httpapi.Answer(w, http.StatusOK, listed)
}

func webOf(plugin *store.Installed) *webView {
	declared := plugin.Manifest
	view := &webView{Key: plugin.Key, Name: declared.Name, Version: plugin.Version, Menu: declared.Menu, Homes: map[string]string{}, UI: declared.UI != nil}
	for _, preset := range declared.RolePresets {
		if preset.Home != nil {
			view.Homes[preset.Key] = *preset.Home
		}
	}
	if declared.Web == nil && declared.Menu.Empty() && len(view.Homes) == 0 {
		return nil
	}
	asset := func(name string) *string {
		address := apiPrefix + "/public/wasm-runtime/" + plugin.Key + "/" + name + "?v=" + plugin.Checksum[:tagLength]
		return &address
	}
	if declared.Web != nil {
		view.Entry = asset(declared.Web.Entry)
		if declared.Web.Style != nil {
			view.Style = asset(*declared.Web.Style)
		}
	}
	for _, slot := range declared.Slots {
		view.Slots = append(view.Slots, slot.Key)
	}
	return view
}

func send(w http.ResponseWriter, file *bundle.File, caching string) error {
	headers := w.Header()
	headers.Set("Content-Type", file.ContentType)
	headers.Set("Cache-Control", caching)
	headers.Set("Content-Security-Policy", publicPolicy)
	headers.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(file.Content)
	return nil
}

func webAsset(w http.ResponseWriter, r *http.Request) error {
	key, name := r.PathValue("key"), r.PathValue("path")
	if !strings.HasPrefix(name, "web/") {
		return setup.NotFound(key)
	}
	db, err := tenant.DB(r.Context())
	if err != nil {
		return err
	}
	file, err := store.File(r.Context(), db, key, name)
	if err != nil {
		return err
	}
	if file == nil {
		return setup.NotFound(key)
	}
	return send(w, file, forever)
}

func publicApp(w http.ResponseWriter, r *http.Request) error {
	ctx, key, wanted := r.Context(), r.PathValue("key"), r.PathValue("path")
	plugin, err := setup.Installed(ctx, key)
	if err != nil {
		return err
	}
	if !plugin.Enabled || plugin.Manifest.Web == nil || plugin.Manifest.Web.Public == nil {
		return setup.NotFound(key)
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	root, caching := strings.TrimRight(*plugin.Manifest.Web.Public, "/"), forHour
	var file *bundle.File
	if wanted != "" {
		if file, err = store.File(ctx, db, key, root+"/"+wanted); err != nil {
			return err
		}
	}
	if file == nil && !strings.Contains(path.Base("/"+wanted), ".") {
		caching = noCache
		if file, err = store.File(ctx, db, key, root+"/"+bundle.PublicIndex); err != nil {
			return err
		}
	}
	if file == nil {
		return setup.NotFound(key)
	}
	w.Header().Set("Referrer-Policy", "same-origin")
	return send(w, file, caching)
}

func interfaces(ctx context.Context) ([]interfaceView, error) {
	plugins, err := installedPlugins(ctx)
	if err != nil {
		return nil, err
	}
	found := []interfaceView{}
	for _, plugin := range plugins {
		if declared := plugin.Manifest.UI; plugin.Enabled && declared != nil {
			found = append(found, interfaceView{
				plugin.Key, declared.Label, declared.Description, plugin.Manifest.Web != nil, declared.HasTokens(), declared.Preview(),
			})
		}
	}
	return found, nil
}

func stylesheet(w http.ResponseWriter, r *http.Request) error {
	missing := fault.New(fault.NotFound, "", "stylesheet not found")
	name, valid := strings.CutSuffix(r.PathValue("file"), ".css")
	if !valid {
		return missing
	}
	db, err := tenant.DB(r.Context())
	if err != nil {
		return err
	}
	fallback := name == coreInterface || name == manifest.DefaultUI
	wanted := &name
	if name == coreInterface {
		wanted = nil
	} else if name == manifest.DefaultUI {
		if wanted, err = preferences.DefaultInterface(r.Context(), db); err != nil {
			return err
		}
	}
	var plugin *store.Installed
	if wanted != nil {
		if plugin, err = store.Find(r.Context(), db, *wanted); err != nil {
			return err
		}
	}
	css, tag := "", `"ui-none"`
	switch {
	case plugin == nil || !plugin.Enabled:
		if !fallback {
			return missing
		}
	case plugin.Manifest.UI == nil:
		return missing
	default:
		css, tag = plugin.Manifest.UI.CSS(), `"ui-`+plugin.Checksum[:tagLength]+`"`
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", noCache)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	w.Header().Set("ETag", tag)
	_, _ = w.Write([]byte(css))
	return nil
}

type directory struct{}

func (directory) HasInterface(ctx context.Context, key string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	plugin, err := store.Find(ctx, db, key)
	return plugin != nil && plugin.Enabled && plugin.Manifest.UI != nil, err
}
