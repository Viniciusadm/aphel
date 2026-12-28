package tenancy

import (
	"context"
	"os"
	"path/filepath"

	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/organization"
)

const folderMode = 0o755

type Exporter interface {
	ExportOrganization(ctx context.Context, path string) error
}

func (c *Control) exporter() Exporter {
	if known := module.Declared[Exporter](c.App); len(known) > 0 {
		return known[0]
	}
	return nil
}

func (c *Control) Exports() bool { return c.exporter() != nil }

func (c *Control) ExportPath(slug string) string {
	return filepath.Join(c.settings.ExportDirectory, slug+"-"+clock.Now().Format("20060102-150405")+".zip")
}

func optional(path string) *string {
	if path == "" {
		return nil
	}
	return &path
}

func (c *Control) BeginDeletion(ctx context.Context, actor Actor, slug, export string) (*Tenant, error) {
	if export != "" && !c.Exports() {
		return nil, fault.New(fault.Configuration, "", "this build has no `org` command to export the tenant")
	}
	one, err := c.Require(ctx, slug)
	if err != nil {
		return nil, err
	}
	if err := c.setStatus(ctx, one, deleting); err != nil {
		return nil, err
	}
	c.Audit(ctx, actor, "tenant.deletion_started", one, Details{"slug": one.Slug, "export": optional(export)})
	return one, nil
}

func (c *Control) Delete(ctx context.Context, actor Actor, one *Tenant, export string) (int, error) {
	removed, err := c.remove(ctx, one, export)
	if err != nil {
		c.failed(ctx, one, "deletion failed: "+err.Error())
		return 0, err
	}
	c.Audit(ctx, actor, "tenant.deleted", one, Details{
		"slug": one.Slug, "database": one.Database, "removed_files": removed, "exported_to": optional(export),
	})
	return removed, nil
}

func (c *Control) remove(ctx context.Context, one *Tenant, export string) (int, error) {
	if one.Status != deleting {
		return 0, fault.New(fault.Conflict, "tenant_status_conflict", "the tenant must be marked for deletion first")
	}
	name, err := one.quotedDatabase()
	if err != nil {
		return 0, err
	}
	removed, err := c.clear(ctx, one, export)
	if err != nil {
		return 0, err
	}
	if _, err := database.Exec(ctx, c.DB, "DROP DATABASE IF EXISTS "+name); err != nil {
		return 0, err
	}
	_, err = database.Exec(ctx, c.DB, "DELETE FROM tenants WHERE id = ?", one.ID)
	return removed, err
}

func (c *Control) clear(ctx context.Context, one *Tenant, export string) (int, error) {
	opened, err := c.Open(ctx, one)
	if err != nil {
		return 0, err
	}
	defer opened.Close()
	ctx = opened.In(ctx)
	if export != "" {
		if err := os.MkdirAll(filepath.Dir(export), folderMode); err != nil {
			return 0, fault.Newf(fault.Configuration, "", "the export directory %s cannot be created: %v", filepath.Dir(export), err)
		}
		if err := c.exporter().ExportOrganization(ctx, export); err != nil {
			return 0, fault.Newf(fault.Internal, "", "the tenant export failed: %v", err)
		}
	}
	files, err := organization.Storage(ctx)
	if err != nil {
		return 0, err
	}
	return files.DeletePrefix(ctx, "")
}
