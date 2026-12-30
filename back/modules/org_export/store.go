package org_export

import (
	"context"

	"aphel/access"
	"aphel/database"
	"aphel/httpapi"
	"aphel/table"
	"aphel/tenant"
)

var rows = table.New[stored]("organization_exports")

func (s *stored) save(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return rows.Update(ctx, db, s)
}

func (s *stored) erase(ctx context.Context, tx *database.Tx) error { return rows.Delete(ctx, tx, s) }

func (s *stored) update(ctx context.Context, tx *database.Tx) error { return rows.Update(ctx, tx, s) }

type named struct {
	stored
	name *string
}

func selectNamed(ctx context.Context, rest string, arguments ...any) ([]named, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(stored database.Row) (found named, err error) {
		return found, stored.Scan(append(rows.Targets(&found.stored), &found.name)...)
	}, "SELECT "+rows.Columns()+", (SELECT u.display_name FROM users u WHERE u.id = requested_by) FROM organization_exports "+rest, arguments...)
}

func find(ctx context.Context, id string) (*stored, *string, error) {
	found, err := selectNamed(ctx, "WHERE id = ?", id)
	if err != nil || len(found) == 0 {
		return nil, nil, err
	}
	return &found[0].stored, found[0].name, nil
}

func list(ctx context.Context, page httpapi.Page) ([]*view, int, error) {
	if err := access.Require(ctx, permission); err != nil {
		return nil, 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM organization_exports")
	if err != nil || *total == 0 {
		return nil, 0, err
	}
	found, err := selectNamed(ctx, "ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", page.Size, page.Offset())
	shown := make([]*view, len(found))
	for index := range found {
		shown[index] = found[index].shown(found[index].name)
	}
	return shown, *total, err
}

func preparing(ctx context.Context, tx *database.Tx) (bool, error) {
	if _, err := database.First(ctx, tx, database.Value[int], "SELECT id FROM organization_settings WHERE id = 1 FOR UPDATE"); err != nil {
		return false, err
	}
	return database.Exists(ctx, tx, "SELECT 1 FROM organization_exports WHERE status IN ('queued', 'running') AND updated_at > UTC_TIMESTAMP(6) - INTERVAL 6 HOUR LIMIT 1")
}
