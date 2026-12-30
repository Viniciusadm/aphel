package tenancy

import (
	"context"

	"aphel/clock"
	"aphel/database"
)

type Host struct {
	Host    string `json:"host"`
	Primary bool   `json:"is_primary"`
}

type Summary struct {
	ID          string        `json:"id"`
	Slug        string        `json:"slug"`
	Name        string        `json:"name"`
	Status      string        `json:"status"`
	Database    string        `json:"database_name"`
	Bytes       *uint64       `json:"database_bytes"`
	LastWriteAt *clock.Moment `json:"last_write_at"`
	MigratedAt  *clock.Moment `json:"migrated_at"`
	LastError   *string       `json:"last_error"`
	CreatedAt   clock.Moment  `json:"created_at"`
	Hosts       []Host        `json:"hosts"`
	Plugins     bool          `json:"plugin_management"`
}

type usage struct {
	database    string
	bytes       *uint64
	lastWriteAt *clock.Moment
}

func (c *Control) List(ctx context.Context) ([]*Summary, error) { return c.summaries(ctx, "") }

func (c *Control) Summary(ctx context.Context, slug string) (*Summary, error) {
	found, err := c.summaries(ctx, " WHERE t.slug = ?", slug)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, noTenant(slug)
	}
	return found[0], nil
}

func (c *Control) summaries(ctx context.Context, chosen string, arguments ...any) ([]*Summary, error) {
	found, err := database.All(ctx, c.DB, func(row database.Row) (*Summary, error) {
		one := &Summary{Hosts: []Host{}}
		return one, row.Scan(&one.ID, &one.Slug, &one.Name, &one.Database, &one.Status, &one.Plugins, &one.MigratedAt, &one.LastError, &one.CreatedAt)
	}, tenantColumns+", t.migrated_at, t.last_error, t.created_at FROM tenants t"+chosen+" ORDER BY t.slug", arguments...)
	if err != nil || len(found) == 0 {
		return found, err
	}
	known := make(map[string]*Summary, 2*len(found))
	for _, one := range found {
		known[one.ID], known[one.Database] = one, one
	}
	_, err = database.All(ctx, c.DB, func(row database.Row) (host Host, err error) {
		var id string
		err = row.Scan(&id, &host.Host, &host.Primary)
		if one := known[id]; one != nil {
			one.Hosts = append(one.Hosts, host)
		}
		return host, err
	}, "SELECT h.tenant_id, h.host, h.is_primary FROM tenant_hosts h JOIN tenants t ON t.id = h.tenant_id"+chosen+
		" ORDER BY h.is_primary DESC, h.host", arguments...)
	if err != nil {
		return nil, err
	}
	used, err := database.All(ctx, c.DB, func(row database.Row) (one usage, err error) {
		return one, row.Scan(&one.database, &one.bytes, &one.lastWriteAt)
	}, "SELECT table_schema, CAST(SUM(data_length + index_length) AS UNSIGNED), MAX(update_time) FROM information_schema.tables"+
		" WHERE table_schema IN (SELECT t.database_name FROM tenants t"+chosen+") GROUP BY table_schema", arguments...)
	if err != nil {
		return found, nil
	}
	for _, one := range used {
		if summary := known[one.database]; summary != nil {
			summary.Bytes, summary.LastWriteAt = one.bytes, one.lastWriteAt
		}
	}
	return found, nil
}
