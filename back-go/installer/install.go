package installer

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/auth"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/identity"
	"aphel/migrate"
	"aphel/modadmin"
	"aphel/module"
	"aphel/organization"
	"aphel/organization/settings"
	"aphel/payload"
	"aphel/tenant"
)

const (
	completed        = "installation.completed"
	longestAdminName = 140
)

type ModuleSettings map[string]map[string]any

type Request struct {
	Organization string         `json:"organization_name"`
	Timezone     string         `json:"timezone"`
	Currency     string         `json:"currency"`
	Locale       string         `json:"locale"`
	AdminName    string         `json:"admin_name"`
	AdminEmail   string         `json:"admin_email"`
	Password     string         `json:"admin_password"`
	BaseURL      *string        `json:"public_base_url"`
	Business     *any           `json:"business"`
	Modules      []string       `json:"modules,default"`
	Settings     ModuleSettings `json:"module_settings,default"`
}

type installation struct {
	name        string
	preferences settings.Preferences
	admin       string
	email       string
	password    string
	config      *organization.Config
	business    *Business
	modules     []*modadmin.Prepared
}

func Available(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return unclaimed(ctx, db, "")
}

func unclaimed(ctx context.Context, q database.Querier, lock string) error {
	free, err := database.First(ctx, q, database.Value[bool], "SELECT NOT EXISTS(SELECT 1 FROM organization_settings"+lock+")")
	if err != nil {
		return err
	}
	if !*free {
		return fault.New(fault.NotFound, "", "the installer is not available")
	}
	return nil
}

func Install(ctx context.Context, request Request) (email string, err error) {
	app, err := module.From(ctx)
	if err != nil {
		return "", err
	}
	if err := Available(ctx); err != nil {
		return "", err
	}
	wanted, err := request.check(ctx, app)
	if err != nil {
		return "", err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	userID := clock.NewID()
	first := access.With(ctx, access.NewScope(userID, access.AdminRole, nil))
	err = db.Transaction(first, func(tx *database.Tx) error { return wanted.store(first, tx, app, userID) })
	if err != nil {
		return "", err
	}
	module.Changed(ctx)
	organization.ConfigurationChanged(ctx)
	return wanted.email, wanted.configure(context.WithoutCancel(ctx), app, userID)
}

func (r *Request) Selected(app *module.App) error {
	business, _ := r.business()
	_, err := prepare(app, slices.Concat(r.Modules, business.required(app)), r.Settings)
	return err
}

func (r *Request) check(ctx context.Context, app *module.App) (*installation, error) {
	business, malformed := r.business()
	modules, err := prepare(app, slices.Concat(r.Modules, business.required(app)), r.Settings)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	wanted := &installation{name: strings.TrimSpace(r.Organization), admin: strings.TrimSpace(r.AdminName), password: r.Password, modules: modules}
	problems.Check("organization_name", settings.NameProblem(wanted.name))
	wanted.preferences = settings.Preferences{Locale: r.Locale, Timezone: r.Timezone, Currency: r.Currency}.Tidy(&problems)
	if letters := utf8.RuneCountInString(wanted.admin); letters == 0 || letters > longestAdminName {
		problems.Check("admin_name", fmt.Sprintf("must have between 1 and %d characters", longestAdminName))
	}
	email, valid := identity.ParseEmail(r.AdminEmail)
	if wanted.email = email; !valid {
		problems.Check("admin_email", "must be a valid email address")
	}
	problems.Check("admin_password", identity.PasswordProblem(r.Password))
	if wanted.config, err = organization.Defaults(ctx); err != nil {
		return nil, err
	}
	if r.BaseURL != nil && strings.TrimSpace(*r.BaseURL) != "" {
		address, valid := organization.ParseBaseURL(*r.BaseURL)
		if wanted.config.PublicBaseURL = &address; !valid {
			problems.Check("public_base_url", "must be an http(s) address")
		}
	}
	problems.Check("business", malformed)
	wanted.business = business.tidy(app, &problems)
	return wanted, problems.Failure("invalid installation")
}

func (r *Request) business() (*Business, string) {
	if r.Business == nil {
		return nil, ""
	}
	written, err := json.Marshal(*r.Business)
	if err != nil {
		return nil, err.Error()
	}
	read := &Business{}
	if err := payload.Decode(written, read); err != nil {
		problem := strings.TrimPrefix(err.Error(), "invalid JSON body: ")
		if refused := fault.From(err); len(refused.Fields) > 0 {
			problem = refused.Fields[0].Message
		}
		problem, _, _ = strings.Cut(problem, " at line ")
		return nil, problem
	}
	return read, ""
}

func prepare(app *module.App, selected []string, given ModuleSettings) ([]*modadmin.Prepared, error) {
	wanted := map[string]bool{}
	refuse := func(problem string) error { return fault.Field("invalid modules", "modules", problem) }
	pending := slices.Sorted(slices.Values(selected))
	for _, declared := range app.Modules() {
		if declared.Required {
			pending = append(pending, declared.Key)
		}
	}
	for len(pending) > 0 {
		key := pending[0]
		pending = pending[1:]
		if wanted[key] {
			continue
		}
		declared, known := app.Module(key)
		if !known {
			return nil, refuse("unknown module: " + key)
		}
		wanted[key] = true
		pending = append(pending, declared.Requires...)
	}
	for key := range given {
		if !wanted[key] {
			return nil, refuse("settings provided for an unselected module")
		}
	}
	var modules []*modadmin.Prepared
	var violations []fault.Violation
	for _, declared := range app.Modules() {
		if !wanted[declared.Key] {
			continue
		}
		prepared, refused := modadmin.Prepare(declared, given[declared.Key])
		for _, violation := range refused {
			violation.Field = "module_settings." + declared.Key + "." + violation.Field
			violations = append(violations, violation)
		}
		modules = append(modules, prepared)
	}
	if len(violations) > 0 {
		return nil, fault.Fields("invalid module settings", violations...)
	}
	return modules, nil
}

func (i *installation) configure(ctx context.Context, app *module.App, userID string) error {
	scope, err := app.LoadScope(ctx, userID)
	if err != nil {
		return err
	}
	if scope == nil {
		return fault.New(fault.Internal, "", "the installation administrator has no access scope")
	}
	ctx = access.With(ctx, scope)
	for _, prepared := range i.modules {
		if prepared.Module.Required || prepared.Module.Lifecycle.Enabled == nil {
			continue
		}
		if err := prepared.Module.Lifecycle.Enabled(ctx); err != nil {
			slog.ErrorContext(ctx, "on_enable failed", "module", prepared.Module.Key, "error", err)
		}
	}
	applyRecorded(ctx, app, i.business.blueprint())
	return nil
}

func (i *installation) keys() []string {
	keys := make([]string, len(i.modules))
	for index, prepared := range i.modules {
		keys[index] = prepared.Module.Key
	}
	return keys
}

func (i *installation) event(userID string) change.Mutation {
	changes := []change.Field{
		{Field: "modules", Old: []string{}, New: i.keys()},
		{Field: "name", New: i.name},
		{Field: "admin_email", New: i.email},
		{Field: "locale", New: i.preferences.Locale},
		{Field: "timezone", New: i.preferences.Timezone},
		{Field: "currency", New: i.preferences.Currency},
	}
	if i.business != nil {
		changes = append(changes, change.Field{Field: "business", New: i.business})
	}
	return change.Mutation{Record: organization.Ref(), Type: completed, Changes: changes, Payload: map[string]any{
		"modules": i.keys(), "business": i.business, "admin_user_id": userID,
		"locale": i.preferences.Locale, "timezone": i.preferences.Timezone, "currency": i.preferences.Currency,
	}}
}

func enabledEvent(prepared *modadmin.Prepared) change.Mutation {
	changes := []change.Field{{Field: "enabled", Old: false, New: true}}
	for _, key := range slices.Sorted(maps.Keys(prepared.Values)) {
		changes = append(changes, change.Field{Field: "settings." + key, New: prepared.Values[key]})
	}
	for _, key := range slices.Sorted(maps.Keys(prepared.Secrets)) {
		redacted := change.Redacted("settings." + key)
		redacted.Old = nil
		changes = append(changes, redacted)
	}
	key := prepared.Module.Key
	return change.Mutation{
		Record: &change.Ref{Type: "module", ID: modadmin.RecordID(key)}, Type: "module.enabled",
		Payload: map[string]any{"key": key}, Changes: changes,
	}
}

func (i *installation) store(ctx context.Context, tx *database.Tx, app *module.App, userID string) error {
	if err := unclaimed(ctx, tx, " FOR UPDATE"); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO organization_settings (id, name, locale, timezone, currency, installed_at) VALUES (1, ?, ?, ?, ?, CURRENT_TIMESTAMP(6))",
		i.name, i.preferences.Locale, i.preferences.Timezone, i.preferences.Currency)
	if err != nil {
		return err
	}
	admin, err := createRoles(ctx, tx, app)
	if err != nil {
		return err
	}
	now := clock.Now()
	_, err = database.Exec(ctx, tx, "INSERT INTO users (id, email, password_hash, display_name, status, role_id, joined_at, email_verified_at) VALUES (?, ?, ?, ?, 'active', ?, ?, ?)",
		userID, i.email, auth.HashPassword(i.password), i.admin, admin, now, now)
	if database.Duplicated(err) {
		return fault.New(fault.Conflict, "email_taken", "email is already registered")
	}
	if err != nil {
		return err
	}
	if err := migrate.SeedAll(ctx, tx, app); err != nil {
		return err
	}
	if err := i.config.Save(ctx, tx); err != nil {
		return err
	}
	if err := i.business.save(ctx, tx); err != nil {
		return err
	}
	return i.enable(ctx, tx, app, userID)
}

func (i *installation) enable(ctx context.Context, tx *database.Tx, app *module.App, userID string) error {
	keys := i.keys()
	for _, declared := range app.Modules() {
		if declared.Required || slices.Contains(keys, declared.Key) {
			continue
		}
		_, err := database.Exec(ctx, tx, "INSERT INTO installed_modules (module_key, enabled, settings, installed_version) VALUES (?, FALSE, JSON_OBJECT(), ?) ON DUPLICATE KEY UPDATE enabled = FALSE",
			declared.Key, declared.Release())
		if err != nil {
			return err
		}
	}
	for _, prepared := range i.modules {
		written, err := database.JSON(prepared.Values)
		if err != nil {
			return err
		}
		_, err = database.Exec(ctx, tx, "INSERT INTO installed_modules (module_key, enabled, settings, installed_version, enabled_at) VALUES (?, TRUE, ?, ?, CURRENT_TIMESTAMP(6)) "+
			"ON DUPLICATE KEY UPDATE enabled = TRUE, settings = VALUES(settings), installed_version = VALUES(installed_version), enabled_at = VALUES(enabled_at)",
			prepared.Module.Key, written, prepared.Module.Release())
		if err != nil {
			return err
		}
		if err := prepared.StoreSecrets(ctx, tx); err != nil {
			return err
		}
		if prepared.Module.Required {
			continue
		}
		if err := change.Record(ctx, tx, enabledEvent(prepared)); err != nil {
			return err
		}
	}
	return change.Record(ctx, tx, i.event(userID))
}
