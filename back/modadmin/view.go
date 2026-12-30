package modadmin

import (
	"context"
	"log/slog"
	"slices"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
	"aphel/module"
	"aphel/secrets"
)

const (
	secretOwner    = "module"
	anyRequirement = "*"
)

type Compatibility struct {
	Status string  `json:"status"`
	Detail *string `json:"detail"`
}

type Permission struct {
	Permission   string `json:"permission"`
	Label        string `json:"label"`
	RecordScoped bool   `json:"record_scoped"`
}

type Event struct {
	Type        string `json:"event_type"`
	Description string `json:"description"`
}

type Dependency struct {
	Key         string `json:"key"`
	Requirement string `json:"requirement"`
	Installed   bool   `json:"installed"`
	Enabled     bool   `json:"enabled"`
}

type Link struct {
	Key      string `json:"key"`
	Enabled  bool   `json:"enabled"`
	Optional bool   `json:"optional"`
}

type View struct {
	Key                  string           `json:"key"`
	Name                 string           `json:"name"`
	Description          string           `json:"description"`
	Version              string           `json:"version"`
	Oldest               string           `json:"min_aphel_version"`
	Compatibility        Compatibility    `json:"compatibility"`
	Required             bool             `json:"required"`
	Enabled              bool             `json:"enabled"`
	InstalledVersion     *string          `json:"installed_version"`
	UpdateAvailable      bool             `json:"update_available"`
	EnabledAt            *string          `json:"enabled_at"`
	DisabledAt           *string          `json:"disabled_at"`
	ExportedAt           *string          `json:"data_exported_at"`
	PurgedAt             *string          `json:"data_purged_at"`
	Permissions          []Permission     `json:"permissions"`
	Events               []Event          `json:"events"`
	Schema               []module.Setting `json:"settings_schema"`
	Settings             settings         `json:"settings"`
	Secrets              []string         `json:"configured_secrets"`
	Dependencies         []Dependency     `json:"dependencies"`
	OptionalDependencies []Link           `json:"optional_dependencies"`
	Dependents           []Link           `json:"dependents"`
	EnabledDependents    []string         `json:"enabled_dependents"`
	ExtensionDependents  []string         `json:"extension_dependents"`
	HeldBy               *string          `json:"held_by"`
	CanTest              bool             `json:"can_test"`
	HasHints             bool             `json:"has_setup_hints"`

	declared module.Module
	state    *state
}

func List(ctx context.Context) ([]*View, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := states(ctx)
	if err != nil {
		return nil, err
	}
	held, err := holders(ctx)
	if err != nil {
		return nil, err
	}
	extensions, err := dependents(ctx)
	if err != nil {
		slog.WarnContext(ctx, "could not list the extensions that use modules", "error", err)
	}
	manages := scope.Has(access.SettingsManage)
	var configured map[string][]string
	if manages {
		if configured, err = configuredSecrets(ctx, app); err != nil {
			return nil, err
		}
	}
	declared := app.Modules()
	views := make([]*View, len(declared))
	for index, one := range declared {
		view := describe(one, stored[one.Key])
		view.link(declared, stored)
		if manages {
			view.Settings = Resolved(one.Settings, view.storedSettings())
		}
		view.Secrets = append(view.Secrets, configured[one.Key]...)
		view.ExtensionDependents = append(view.ExtensionDependents, extensions[one.Key]...)
		if holder, kept := held[one.Key]; kept {
			view.HeldBy = &holder
		}
		views[index] = view
	}
	return views, nil
}

func Find(ctx context.Context, key string) (*View, error) {
	views, err := List(ctx)
	if err != nil {
		return nil, err
	}
	for _, view := range views {
		if view.Key == key {
			return view, nil
		}
	}
	return nil, fault.New(fault.NotFound, "module_not_found", "module not found")
}

func describe(declared module.Module, stored *state) *View {
	view := &View{
		Key: declared.Key, Name: declared.Name, Description: declared.Description,
		Version: declared.Release(), Oldest: module.OldestSupported, Compatibility: Compatibility{Status: module.Compatible}, Required: declared.Required,
		Permissions: []Permission{}, Events: []Event{}, Schema: append([]module.Setting{}, declared.Settings...),
		Settings: settings{}, Secrets: []string{},
		Dependencies: []Dependency{}, OptionalDependencies: []Link{}, Dependents: []Link{}, EnabledDependents: []string{}, ExtensionDependents: []string{},
		CanTest: declared.Lifecycle.Test != nil, HasHints: declared.Lifecycle.Hints != nil,
		declared: declared, state: stored,
	}
	for _, label := range declared.PermissionLabels {
		scoped := slices.ContainsFunc(declared.Permissions, func(one access.Definition) bool {
			return string(one.Permission) == label.Permission && one.RecordScoped
		})
		view.Permissions = append(view.Permissions, Permission{label.Permission, label.Label, scoped})
	}
	for _, event := range declared.Events {
		view.Events = append(view.Events, Event(event))
	}
	if stored != nil {
		view.Enabled, view.InstalledVersion = stored.Enabled, &stored.Version
		view.UpdateAvailable = stored.Enabled && stored.Version != view.Version
		view.EnabledAt, view.DisabledAt = clock.OptionalText(stored.EnabledAt), clock.OptionalText(stored.DisabledAt)
		view.ExportedAt, view.PurgedAt = clock.OptionalText(stored.ExportedAt), clock.OptionalText(stored.PurgedAt)
	}
	return view
}

func (v *View) storedSettings() settings {
	if v.state == nil {
		return nil
	}
	return v.state.Settings
}

func (v *View) link(all []module.Module, stored map[string]*state) {
	enabled := func(key string) bool { return stored[key] != nil && stored[key].Enabled }
	compiled := func(key string) bool {
		return slices.ContainsFunc(all, func(one module.Module) bool { return one.Key == key })
	}
	for _, key := range v.declared.Requires {
		v.Dependencies = append(v.Dependencies, Dependency{key, anyRequirement, compiled(key), enabled(key)})
	}
	for _, key := range v.declared.After {
		if compiled(key) {
			v.OptionalDependencies = append(v.OptionalDependencies, Link{key, enabled(key), true})
		}
	}
	for _, one := range all {
		hard := slices.Contains(one.Requires, v.Key)
		if hard || slices.Contains(one.After, v.Key) {
			v.Dependents = append(v.Dependents, Link{one.Key, enabled(one.Key), !hard})
		}
		if hard && enabled(one.Key) {
			v.EnabledDependents = append(v.EnabledDependents, one.Key)
		}
	}
}

func configuredSecrets(ctx context.Context, app *module.App) (map[string][]string, error) {
	var owners []string
	for _, declared := range app.Modules() {
		if slices.ContainsFunc(declared.Settings, module.Setting.Secret) {
			owners = append(owners, declared.Key)
		}
	}
	found, err := secrets.Configured(ctx, secretOwner, owners...)
	names := map[string][]string{}
	for _, key := range found {
		names[key.OwnerID] = append(names[key.OwnerID], key.Name)
	}
	return names, err
}

func holders(ctx context.Context) (map[string]string, error) {
	sources, err := module.Extensions[module.Holders](ctx)
	if err != nil {
		return nil, err
	}
	held := map[string]string{}
	for _, source := range sources {
		found, err := source(ctx)
		if err != nil {
			return nil, err
		}
		for key, holder := range found {
			held[key] = holder
		}
	}
	return held, nil
}

func dependents(ctx context.Context) (map[string][]string, error) {
	sources, err := module.Extensions[module.Dependents](ctx)
	if err != nil {
		return nil, err
	}
	using := map[string][]string{}
	for _, source := range sources {
		found, err := source(ctx)
		if err != nil {
			return nil, err
		}
		for key, names := range found {
			using[key] = append(using[key], names...)
		}
	}
	return using, nil
}
