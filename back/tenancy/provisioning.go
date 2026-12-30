package tenancy

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/installer"
	"aphel/migrate"
)

const (
	shortestSlug    = 3
	longestSlug     = 40
	longestName     = 140
	longestDatabase = 64
)

var (
	slugs         = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	databaseNames = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)
)

type Registration struct {
	Slug  string
	Name  string
	Hosts []string
}

func invalidSlug(message string) error {
	return fault.New(fault.Validation, "tenant_slug_invalid", message)
}

func checkHost(written string) (string, error) {
	host, valid := NormalizeHost(written)
	if !valid {
		return "", fault.Newf(fault.Validation, "tenant_host_invalid", "%q is not a valid host", written)
	}
	return host, nil
}

func (r *Registration) check() error {
	if len(r.Slug) < shortestSlug || len(r.Slug) > longestSlug || !slugs.MatchString(r.Slug) {
		return invalidSlug("the slug must have 3 to 40 lowercase letters, digits or single hyphens inside")
	}
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" || utf8.RuneCountInString(r.Name) > longestName {
		return fault.Newf(fault.Validation, "tenant_name_invalid", "the tenant name must have 1 to %d characters", longestName)
	}
	var hosts []string
	for _, written := range r.Hosts {
		host, err := checkHost(written)
		if err != nil {
			return err
		}
		if !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	if len(hosts) == 0 {
		return fault.New(fault.Validation, "tenant_host_invalid", "a tenant needs at least one host")
	}
	r.Hosts = hosts
	return nil
}

func taken(err error, code, message string) error {
	if database.Duplicated(err) {
		return fault.New(fault.Conflict, code, message)
	}
	return err
}

func hostTaken(err error, host string) error {
	return taken(err, "tenant_host_taken", "the host "+host+" is already in use")
}

func (c *Control) Register(ctx context.Context, actor Actor, wanted Registration) (*Tenant, error) {
	if err := wanted.check(); err != nil {
		return nil, err
	}
	one := &Tenant{clock.NewID(), wanted.Slug, wanted.Name, c.databaseName(wanted.Slug), provisioning, true}
	if len(one.Database) > longestDatabase {
		return nil, fault.Newf(fault.Validation, "tenant_slug_invalid", "the database name %q is longer than %d characters", one.Database, longestDatabase)
	}
	err := c.DB.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		_, err := database.Exec(ctx, tx, "INSERT INTO tenants (id, slug, name, database_name, status) VALUES (?, ?, ?, ?, ?)",
			one.ID, one.Slug, one.Name, one.Database, one.Status)
		if err != nil {
			return taken(err, "tenant_slug_taken", "another tenant already uses this slug")
		}
		for index, host := range wanted.Hosts {
			_, err := database.Exec(ctx, tx, "INSERT INTO tenant_hosts (host, tenant_id, is_primary) VALUES (?, ?, ?)", host, one.ID, index == 0)
			if err != nil {
				return hostTaken(err, host)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	c.Audit(ctx, actor, "tenant.created", one, Details{"slug": one.Slug, "hosts": wanted.Hosts, "database": one.Database})
	return one, nil
}

func (c *Control) Provision(ctx context.Context, one *Tenant, install *installer.Request) error {
	if err := c.provision(ctx, one, install); err != nil {
		c.failed(ctx, one, "provisioning failed: "+err.Error())
		return err
	}
	return c.setStatus(ctx, one, Active)
}

func (c *Control) provision(ctx context.Context, one *Tenant, install *installer.Request) error {
	name, err := one.quotedDatabase()
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, c.DB, "CREATE DATABASE "+name+" CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		return err
	}
	if err := c.MigrateTenant(ctx, one); err != nil || install == nil {
		return err
	}
	opened, err := c.Open(ctx, one)
	if err != nil {
		return err
	}
	defer opened.Close()
	_, err = installer.Install(opened.In(ctx), *install)
	return err
}

func (t *Tenant) quotedDatabase() (string, error) {
	if !databaseNames.MatchString(t.Database) {
		return "", fault.Newf(fault.Internal, "", "refusing the database name %q", t.Database)
	}
	return database.Quote(t.Database), nil
}

func (c *Control) failed(ctx context.Context, one *Tenant, problem string) {
	if _, err := database.Exec(ctx, c.DB, "UPDATE tenants SET last_error = ? WHERE id = ?", problem, one.ID); err != nil {
		slog.ErrorContext(ctx, "could not record the tenant error", "tenant", one.Slug, "error", err)
	}
}

func (c *Control) MigrateTenant(ctx context.Context, one *Tenant) error {
	err := c.migrate(ctx, one)
	if err != nil {
		c.failed(ctx, one, "migration failed: "+err.Error())
		return err
	}
	_, unrecorded := database.Exec(ctx, c.DB, "UPDATE tenants SET migrated_at = UTC_TIMESTAMP(6), last_error = NULL WHERE id = ?", one.ID)
	if unrecorded != nil {
		slog.ErrorContext(ctx, "could not record the migration state", "tenant", one.Slug, "error", unrecorded)
	}
	return nil
}

func (c *Control) migrate(ctx context.Context, one *Tenant) error {
	opened, err := c.Open(ctx, one)
	if err != nil {
		return err
	}
	defer opened.Close()
	return migrate.Run(opened.In(ctx), opened.db, c.App)
}

func (c *Control) MigrateAll(ctx context.Context) (migrated, failed int, err error) {
	if err := c.Migrate(ctx); err != nil {
		return 0, 0, err
	}
	found, err := database.All(ctx, c.DB, scanTenant,
		tenantColumns+" FROM tenants t WHERE t.status IN ('active', 'suspended') ORDER BY t.slug")
	if err != nil {
		return 0, 0, err
	}
	for index := range found {
		one := &found[index]
		slog.InfoContext(ctx, "running tenant migrations", "tenant", one.Slug)
		if err := c.MigrateTenant(ctx, one); err != nil {
			slog.ErrorContext(ctx, "tenant migrations failed", "tenant", one.Slug, "error", err)
			failed++
			continue
		}
		migrated++
	}
	return migrated, failed, nil
}
