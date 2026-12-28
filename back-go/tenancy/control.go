package tenancy

import (
	"context"
	"embed"
	"net/url"
	"strings"

	"aphel/config"
	"aphel/database"
	"aphel/fault"
	"aphel/migrate"
	"aphel/module"
	"aphel/tenant"
)

const controlConnections = 5

//go:embed migrations/*.sql
var migrationFiles embed.FS

type Control struct {
	DB       *database.DB
	App      *module.App
	settings config.Control
}

func Connect(ctx context.Context, settings config.Control, app *module.App) (*Control, error) {
	name, err := database.NameOf(settings.DatabaseURL)
	if err != nil {
		return nil, fault.New(fault.Configuration, "", "CONTROL_DATABASE_URL is invalid: "+err.Error())
	}
	if name == "" {
		return nil, fault.New(fault.Configuration, "", "CONTROL_DATABASE_URL must name the control database")
	}
	db, err := database.Open(ctx, settings.DatabaseURL, controlConnections)
	if err != nil {
		return nil, err
	}
	return &Control{db, app, settings}, nil
}

func (c *Control) Close() error { return c.DB.Close() }

func (c *Control) Migrate(ctx context.Context) error {
	scripts, err := migrate.Read(migrationFiles, "migrations")
	if err != nil {
		return err
	}
	return migrate.Apply(ctx, c.DB, scripts)
}

func (c *Control) databaseName(slug string) string {
	return c.DB.Name() + "_" + strings.ReplaceAll(slug, "-", "_")
}

func (c *Control) Address(one *Tenant) (string, error) {
	address, err := url.Parse(c.settings.DatabaseURL)
	if err != nil {
		return "", err
	}
	address.Path = "/" + one.Database
	return address.String(), nil
}

type Opened struct {
	Tenant  *Tenant
	Current *tenant.Tenant
	db      *database.DB
	app     *module.App
}

func (c *Control) Open(ctx context.Context, one *Tenant) (*Opened, error) {
	db, err := c.DB.Sibling(ctx, one.Database, c.settings.TenantConnections)
	if err != nil {
		return nil, err
	}
	current := tenant.New(one.ID, db)
	current.Slug = one.Slug
	current.AllowPlugins(one.Plugins)
	return &Opened{one, current, db, c.App}, nil
}

func (o *Opened) In(ctx context.Context) context.Context {
	return module.With(tenant.With(ctx, o.Current), o.app)
}

func (o *Opened) Close() error { return o.db.Close() }

const tenantColumns = "SELECT t.id, t.slug, t.name, t.database_name, t.status, t.plugin_management_enabled"

func (t *Tenant) targets() []any {
	return []any{&t.ID, &t.Slug, &t.Name, &t.Database, &t.Status, &t.Plugins}
}

func scanTenant(row database.Row) (found Tenant, err error) {
	return found, row.Scan(found.targets()...)
}

func (c *Control) Find(ctx context.Context, slug string) (*Tenant, error) {
	return database.First(ctx, c.DB, scanTenant, tenantColumns+" FROM tenants t WHERE t.slug = ?", slug)
}

func (c *Control) Require(ctx context.Context, slug string) (*Tenant, error) {
	found, err := c.Find(ctx, slug)
	if err == nil && found == nil {
		err = noTenant(slug)
	}
	return found, err
}

func noTenant(slug string) error {
	return fault.Newf(fault.NotFound, "tenant_not_found", "no tenant has the slug %q", slug)
}

func (c *Control) CountActive(ctx context.Context) int64 {
	count, err := database.First(ctx, c.DB, database.Value[int64], "SELECT COUNT(*) FROM tenants WHERE status = 'active'")
	if err != nil || count == nil {
		return 0
	}
	return *count
}
