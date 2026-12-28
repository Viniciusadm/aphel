package tenancy

import (
	"context"
	"slices"

	"aphel/database"
	"aphel/fault"
)

func (c *Control) setStatus(ctx context.Context, one *Tenant, status string) error {
	_, err := database.Exec(ctx, c.DB, "UPDATE tenants SET status = ? WHERE id = ?", status, one.ID)
	if err == nil {
		one.Status = status
	}
	return err
}

func (c *Control) Suspend(ctx context.Context, actor Actor, slug string) error {
	return c.move(ctx, actor, slug, Active, Suspended, "tenant.suspended")
}

func (c *Control) Resume(ctx context.Context, actor Actor, slug string) error {
	return c.move(ctx, actor, slug, Suspended, Active, "tenant.resumed")
}

func (c *Control) move(ctx context.Context, actor Actor, slug, from, to, action string) error {
	one, err := c.Require(ctx, slug)
	if err != nil {
		return err
	}
	if one.Status != from {
		return fault.Newf(fault.Conflict, "tenant_status_conflict", "the tenant is %s, not %s", one.Status, from)
	}
	if err := c.setStatus(ctx, one, to); err != nil {
		return err
	}
	c.Audit(ctx, actor, action, one, Details{"slug": one.Slug})
	return nil
}

func (c *Control) AllowPlugins(ctx context.Context, actor Actor, slug string, allowed bool) error {
	one, err := c.Require(ctx, slug)
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, c.DB, "UPDATE tenants SET plugin_management_enabled = ? WHERE id = ?", allowed, one.ID); err != nil {
		return err
	}
	c.Audit(ctx, actor, "tenant.features_updated", one, Details{"slug": one.Slug, "plugin_management": allowed})
	return nil
}

func (c *Control) hostChange(ctx context.Context, actor Actor, slug, written, action string, change func(one *Tenant, host string) error) error {
	one, err := c.Require(ctx, slug)
	if err != nil {
		return err
	}
	host, err := checkHost(written)
	if err != nil {
		return err
	}
	if err := change(one, host); err != nil {
		return err
	}
	c.Audit(ctx, actor, action, one, Details{"slug": one.Slug, "host": host})
	return nil
}

func (c *Control) AddHost(ctx context.Context, actor Actor, slug, written string) error {
	return c.hostChange(ctx, actor, slug, written, "tenant.host_added", func(one *Tenant, host string) error {
		_, err := database.Exec(ctx, c.DB, "INSERT INTO tenant_hosts (host, tenant_id, is_primary)"+
			" SELECT ?, ?, NOT EXISTS (SELECT 1 FROM tenant_hosts WHERE tenant_id = ?)", host, one.ID, one.ID)
		return hostTaken(err, host)
	})
}

func lockHosts(ctx context.Context, tx *database.Tx, one *Tenant, host string) (hosts []Host, at int, err error) {
	hosts, err = database.All(ctx, tx, func(row database.Row) (found Host, err error) {
		return found, row.Scan(&found.Host, &found.Primary)
	}, "SELECT host, is_primary FROM tenant_hosts WHERE tenant_id = ? FOR UPDATE", one.ID)
	if err != nil {
		return nil, 0, err
	}
	at = slices.IndexFunc(hosts, func(known Host) bool { return known.Host == host })
	if at < 0 {
		return nil, 0, fault.New(fault.NotFound, "tenant_host_not_found", "the tenant has no host "+host)
	}
	return hosts, at, nil
}

func makePrimary(ctx context.Context, tx *database.Tx, one *Tenant, host string) error {
	_, err := database.Exec(ctx, tx, "UPDATE tenant_hosts SET is_primary = (host = ?) WHERE tenant_id = ?", host, one.ID)
	return err
}

func (c *Control) RemoveHost(ctx context.Context, actor Actor, slug, written string) error {
	return c.hostChange(ctx, actor, slug, written, "tenant.host_removed", func(one *Tenant, host string) error {
		return c.DB.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			hosts, at, err := lockHosts(ctx, tx, one, host)
			if err != nil {
				return err
			}
			if len(hosts) == 1 {
				return fault.New(fault.Conflict, "tenant_last_host", "a tenant needs at least one host")
			}
			if _, err := database.Exec(ctx, tx, "DELETE FROM tenant_hosts WHERE host = ?", host); err != nil || !hosts[at].Primary {
				return err
			}
			return makePrimary(ctx, tx, one, slices.Delete(hosts, at, at+1)[0].Host)
		})
	})
}

func (c *Control) SetPrimaryHost(ctx context.Context, actor Actor, slug, written string) error {
	return c.hostChange(ctx, actor, slug, written, "tenant.primary_host_changed", func(one *Tenant, host string) error {
		return c.DB.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			if _, _, err := lockHosts(ctx, tx, one, host); err != nil {
				return err
			}
			return makePrimary(ctx, tx, one, host)
		})
	})
}
