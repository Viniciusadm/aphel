package setup

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/guest"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/pages"
	"aphel/modules/wasm_runtime/store"
	"aphel/secrets"
	"aphel/tenant"
)

type SettingView struct {
	Key         string                   `json:"key"`
	Label       string                   `json:"label"`
	Kind        string                   `json:"type"`
	Help        *string                  `json:"help"`
	Min         *int64                   `json:"min"`
	Max         *int64                   `json:"max"`
	Group       *string                  `json:"group"`
	Options     []manifest.SettingOption `json:"options"`
	OptionsFrom *manifest.OptionsSource  `json:"options_from"`
	Mask        *string                  `json:"mask"`
	Scheme      *string                  `json:"credential_scheme"`
	Labels      []string                 `json:"credential_labels"`
	Value       any                      `json:"value"`
	Configured  *bool                    `json:"configured"`
}

type permissionView struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description *string  `json:"description"`
	GrantTo     []string `json:"grant_to"`
}

type presetView struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description *string  `json:"description"`
	Permissions []string `json:"permissions"`
	Scope       string   `json:"scope"`
}

type scopeView struct {
	RecordType string `json:"record_type"`
	Scope      string `json:"permission_scope"`
}

type Declarations struct {
	Entities           []string         `json:"entities"`
	Extended           []string         `json:"extended_types"`
	Hooks              []string         `json:"hooks"`
	Events             []string         `json:"events"`
	Routes             []string         `json:"routes"`
	PublicRoutes       []string         `json:"public_routes"`
	Requires           []string         `json:"requires"`
	OptionalRequires   []string         `json:"optional_requires"`
	Permissions        []permissionView `json:"permissions"`
	AllowedHosts       []string         `json:"allowed_hosts"`
	Schedules          []string         `json:"schedules"`
	Secrets            []string         `json:"secrets"`
	Actions            []string         `json:"actions"`
	Emits              []string         `json:"emits"`
	Notifications      []string         `json:"notifications"`
	Widgets            []string         `json:"widgets"`
	Operations         []string         `json:"operations"`
	OptionalOperations []string         `json:"optional_operations"`
	RolePresets        []presetView     `json:"role_presets"`
	EntityScopes       []scopeView      `json:"entity_scopes"`
	UniqueFields       []string         `json:"unique_fields"`
	Menu               manifest.Menu    `json:"menu"`
	Replaces           []string         `json:"replaces"`
	UI                 *string          `json:"ui"`
	HasWeb             bool             `json:"has_web"`
}

type PackReference struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

type View struct {
	Key         string  `json:"key"`
	Name        string  `json:"name"`
	Version     string  `json:"version"`
	Description *string `json:"description"`
	Enabled     bool    `json:"enabled"`
	Declarations
	BackendError *string        `json:"backend_error"`
	Settings     []SettingView  `json:"settings"`
	Grants       []GrantStatus  `json:"grants"`
	Ungranted    []string       `json:"ungranted_roles"`
	InstalledAt  string         `json:"installed_at"`
	UpdatedAt    string         `json:"updated_at"`
	Pack         *PackReference `json:"pack"`
}

type ConsentView struct {
	Key              string  `json:"key"`
	Name             string  `json:"name"`
	Version          string  `json:"version"`
	Description      *string `json:"description"`
	InstalledVersion *string `json:"installed_version"`
	Declarations
	Grants    []GrantStatus `json:"grants"`
	Conflicts []Conflict    `json:"conflicts"`
	Holding   []HoldPlan    `json:"module_conflicts"`
}

func mapped[T, R any](items []T, describe func(*T) R) []R {
	found := make([]R, len(items))
	for index := range items {
		found[index] = describe(&items[index])
	}
	return found
}

func listed[T any](items []T) []T { return append([]T{}, items...) }

func declarations(app *module.App, plugin *manifest.Manifest) Declarations {
	extended := mapped(plugin.Fields, func(added *manifest.ExtensionField) string { return added.RecordType })
	slices.Sort(extended)
	described := Declarations{
		Entities: listed(plugin.RecordTypes()), Extended: slices.Compact(extended), Events: listed(plugin.Events),
		Hooks: mapped(plugin.Hooks.Subscribe, func(hook *manifest.Subscription) string {
			return hook.Hook + " (" + strings.Join(hook.RecordTypes, ", ") + ")"
		}),
		Routes: routesFor(plugin, manifest.Private), PublicRoutes: publicRoutes(plugin),
		Requires: listed(plugin.Requires), OptionalRequires: listed(plugin.OptionalRequires),
		Permissions: mapped(plugin.Permissions, func(known *manifest.Permission) permissionView {
			return permissionView{known.Key, known.Label, known.Description, listed(known.GrantTo)}
		}),
		AllowedHosts:  listed(plugin.HTTP.AllowedHosts),
		Schedules:     mapped(plugin.Schedules, func(known *manifest.Schedule) string { return known.Name + " (" + known.Cron + ")" }),
		Secrets:       []string{},
		Actions:       mapped(plugin.Actions, func(known *manifest.Action) string { return known.Label }),
		Emits:         mapped(plugin.Emits, func(known *manifest.Emit) string { return known.Label }),
		Notifications: mapped(plugin.Notifications, func(known *manifest.Notification) string { return known.Label }),
		Widgets:       mapped(plugin.Widgets, func(known *manifest.Widget) string { return known.Title }),
		Operations:    listed(plugin.Operations), OptionalOperations: listed(plugin.OptionalOperations),
		RolePresets: mapped(plugin.RolePresets, func(known *manifest.RolePreset) presetView {
			return presetView{known.Key, known.Label, known.Description, listed(known.Permissions), known.Scope}
		}),
		EntityScopes: []scopeView{}, UniqueFields: uniqueFields(plugin), Menu: plugin.Menu,
		Replaces: listed(HeldModules(app, plugin)), HasWeb: plugin.Web != nil,
	}
	for _, setting := range plugin.Settings {
		if setting.Sensitive() {
			described.Secrets = append(described.Secrets, setting.Key)
		}
	}
	for index := range plugin.Entities {
		entity := &plugin.Entities[index]
		if reach := entityReach(entity); entity.PermissionScope != nil && reach != nil {
			described.EntityScopes = append(described.EntityScopes, scopeView{plugin.RecordType(entity.Key), reach.String()})
		}
	}
	if plugin.UI != nil {
		described.UI = &plugin.UI.Label
	}
	return described
}

func routesFor(plugin *manifest.Manifest, audience manifest.RouteAudience) []string {
	found := []string{}
	for index := range plugin.Routes {
		if route := &plugin.Routes[index]; route.Audience() == audience {
			found = append(found, route.Method+" "+route.Path)
		}
	}
	return found
}

func publicRoutes(plugin *manifest.Manifest) []string {
	found := routesFor(plugin, manifest.Public)
	if plugin.Web != nil && plugin.Web.Public != nil {
		found = append(found, "GET /p/"+plugin.Key+"/")
	}
	return append(found, pages.Routes(plugin)...)
}

func uniqueFields(plugin *manifest.Manifest) []string {
	found := []string{}
	for _, entity := range plugin.Entities {
		for _, declared := range entity.Fields {
			if declared.Unique {
				found = append(found, plugin.RecordType(entity.Key)+"."+declared.Key)
			}
		}
	}
	for _, declared := range plugin.Fields {
		if declared.Unique {
			found = append(found, declared.RecordType+"."+declared.Key)
		}
	}
	return found
}

func Settings(ctx context.Context, plugin *store.Installed) ([]SettingView, error) {
	values := plugin.EffectiveSettings()
	described := []SettingView{}
	for index := range plugin.Manifest.Settings {
		setting := &plugin.Manifest.Settings[index]
		view := SettingView{
			Key: setting.Key, Label: setting.Label, Kind: setting.Kind, Help: setting.Help, Min: setting.Min, Max: setting.Max, Group: setting.Group,
			Options: listed(setting.Options), OptionsFrom: setting.OptionsFrom, Mask: setting.Mask, Scheme: setting.CredentialScheme,
			Labels: listed(setting.CredentialLabels), Value: values[setting.Key],
		}
		if setting.Sensitive() {
			known, err := secrets.Reveal(ctx, guest.SecretKey(plugin.Key, setting))
			if err != nil {
				return nil, err
			}
			configured := known != nil
			view.Configured = &configured
		}
		described = append(described, view)
	}
	return described, nil
}

func Describe(ctx context.Context, plugins ...store.Installed) ([]View, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	packs := map[string]*PackReference{}
	if slices.ContainsFunc(plugins, func(plugin store.Installed) bool { return plugin.Pack != nil }) {
		known, err := store.Packs(ctx, db)
		if err != nil {
			return nil, err
		}
		for _, pack := range known {
			packs[pack.Key] = &PackReference{pack.Key, pack.Name, pack.Version}
		}
	}
	views := make([]View, len(plugins))
	for index := range plugins {
		plugin := &plugins[index]
		view := View{
			Key: plugin.Key, Name: plugin.Name, Version: plugin.Version, Description: plugin.Description, Enabled: plugin.Enabled,
			Declarations: declarations(app, plugin.Manifest), Ungranted: []string{},
			InstalledAt: clock.Offset(plugin.InstalledAt), UpdatedAt: clock.Offset(plugin.UpdatedAt),
		}
		if plugin.Pack != nil {
			view.Pack = packs[*plugin.Pack]
		}
		if loaded := current.Plugin(plugin.Key); loaded != nil {
			if failure := loaded.Failure(); failure != "" {
				view.BackendError = &failure
			}
		}
		if view.Settings, err = Settings(ctx, plugin); err != nil {
			return nil, err
		}
		if view.Grants, err = GrantStatuses(ctx, db, plugin.Manifest); err != nil {
			return nil, err
		}
		for _, status := range view.Grants {
			if !status.RoleExists || status.Granted < status.Expected {
				view.Ungranted = append(view.Ungranted, status.Role)
			}
		}
		views[index] = view
	}
	return views, nil
}

func DescribeOne(ctx context.Context, plugin *store.Installed) (*View, error) {
	views, err := Describe(ctx, *plugin)
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

func (p *Prepared) Consent(ctx context.Context) (*ConsentView, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	declared := p.Package.Manifest
	view := &ConsentView{
		Key: declared.Key, Name: declared.Name, Version: declared.Version, Description: declared.Description,
		Declarations: declarations(app, declared), Conflicts: listed(p.Conflicts), Holding: listed(p.Holding),
	}
	if p.Previous != nil {
		view.InstalledVersion = &p.Previous.Version
	}
	view.Grants, err = GrantStatuses(ctx, db, declared)
	return view, err
}

func SettingsAccess(ctx context.Context, plugin *store.Installed) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	if declared := plugin.Manifest.SettingsPermission; declared != nil && !scope.Has(access.SystemManage) {
		return access.Require(ctx, access.Permission(*declared))
	}
	return access.Require(ctx, access.SystemManage)
}

type Outcome struct {
	Status  int
	Changed bool
	Key     string
	Version string
	Body    any
}

type Request struct {
	Content []byte
	Presets []string
	DryRun  bool
	Consent Consent
}

func outcome(status int, key, version string, body any) *Outcome {
	return &Outcome{Status: cmp.Or(status, http.StatusOK), Changed: status != http.StatusOK, Key: key, Version: version, Body: body}
}
