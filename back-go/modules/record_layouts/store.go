package record_layouts

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/record"
	"aphel/tenant"
)

type ruler struct {
	zone   *string
	layout database.Stored[FormLayout]
}

func scanRuler(row database.Row) (found ruler, err error) {
	return found, row.Scan(&found.zone, &found.layout)
}

func ruling(ctx context.Context, kind string, mode record.Mode) (*FormLayout, *time.Location, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, nil, err
	}
	first := editing
	if mode == record.Creating {
		first = creating
	}
	found, err := database.First(ctx, db, scanRuler, "SELECT o.timezone, l.layout FROM organization_settings o "+
		"JOIN form_layouts l ON l.record_type = ? AND l.context IN (?, 'create') WHERE o.id = 1 ORDER BY l.context = ? DESC LIMIT 1", kind, first, first)
	if err != nil || found == nil {
		return nil, nil, err
	}
	zone := time.UTC
	if found.zone != nil {
		if known, valid := clock.Zone(*found.zone); valid {
			zone = known
		}
	}
	return &found.layout.Value, zone, nil
}
