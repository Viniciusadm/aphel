package tenancy

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"aphel/database"
)

const refreshEvery = 5 * time.Second

type snapshot struct {
	hosts   map[string]*Tenant
	tenants map[string]*Tenant
}

type Directory struct {
	control *Control
	current atomic.Pointer[snapshot]
}

func Load(ctx context.Context, control *Control) (*Directory, error) {
	directory := &Directory{control: control}
	return directory, directory.Refresh(ctx)
}

func (d *Directory) Refresh(ctx context.Context) error {
	type row struct {
		tenant Tenant
		host   *string
	}
	rows, err := database.All(ctx, d.control.DB, func(stored database.Row) (found row, err error) {
		return found, stored.Scan(append(found.tenant.targets(), &found.host)...)
	}, tenantColumns+", h.host FROM tenants t LEFT JOIN tenant_hosts h ON h.tenant_id = t.id")
	if err != nil {
		return err
	}
	loaded := &snapshot{map[string]*Tenant{}, map[string]*Tenant{}}
	for index := range rows {
		one := &rows[index].tenant
		if known := loaded.tenants[one.ID]; known != nil {
			one = known
		}
		loaded.tenants[one.ID] = one
		if rows[index].host == nil {
			continue
		}
		if host, valid := NormalizeHost(*rows[index].host); valid {
			loaded.hosts[host] = one
		}
	}
	d.current.Store(loaded)
	return nil
}

func (d *Directory) Host(host string) *Tenant { return d.current.Load().hosts[host] }

func (d *Directory) Tenant(id string) *Tenant { return d.current.Load().tenants[id] }

func (d *Directory) Tenants() []*Tenant {
	return slices.SortedFunc(maps.Values(d.current.Load().tenants), func(left, right *Tenant) int {
		return strings.Compare(left.Slug, right.Slug)
	})
}

func (d *Directory) Follow(ctx context.Context, runtimes *Runtimes) {
	ticker := time.NewTicker(refreshEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := d.Refresh(ctx); err != nil {
			slog.WarnContext(ctx, "could not refresh the tenant directory", "error", err)
			continue
		}
		runtimes.Retain(d)
	}
}
