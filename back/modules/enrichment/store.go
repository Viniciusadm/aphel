package enrichment

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
)

type stored struct {
	ID        string
	CompanyID string
	CNPJ      string
	Source    string
	Data      database.Stored[map[string]string]
	FetchedAt clock.Moment
}

func scanLookup(row database.Row) (found stored, err error) {
	return found, row.Scan(&found.ID, &found.CompanyID, &found.CNPJ, &found.Source, &found.Data, &found.FetchedAt)
}

func keep(ctx context.Context, lookup *stored, by string, forgotten time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, db, "DELETE FROM enrichment_lookups WHERE fetched_at < ?", forgotten); err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "INSERT INTO enrichment_lookups (id, record_type, record_id, cnpj, source, data, fetched_by, fetched_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		lookup.ID, company, lookup.CompanyID, lookup.CNPJ, lookup.Source, lookup.Data, by, lookup.FetchedAt)
	return err
}

func findLookup(ctx context.Context, id string) (*stored, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scanLookup, "SELECT id, record_id, cnpj, source, data, fetched_at FROM enrichment_lookups WHERE record_type = ? AND id = ?", company, id)
}

type filled struct {
	item, field, value string
}

func rememberSources(ctx context.Context, tx *database.Tx, lookup *stored, applied []filled, by string, at time.Time) error {
	s := database.NewStatement("INSERT INTO enrichment_field_sources (id, record_type, record_id, field_key, data_key, source, source_reference, value_snapshot, fetched_at, applied_by, applied_at) VALUES")
	for index, one := range applied {
		if index > 0 {
			s.Add(",")
		}
		s.Add(" (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", clock.NewID(), company, lookup.CompanyID, one.field, one.item, lookup.Source, lookup.CNPJ, one.value, lookup.FetchedAt, by, at)
	}
	_, err := database.Run(ctx, tx, s.Add(" ON DUPLICATE KEY UPDATE data_key = VALUES(data_key), source = VALUES(source), source_reference = VALUES(source_reference), "+
		"value_snapshot = VALUES(value_snapshot), fetched_at = VALUES(fetched_at), applied_by = VALUES(applied_by), applied_at = VALUES(applied_at)"))
	return err
}

type fieldSource struct {
	Field     string       `json:"field_key"`
	Item      string       `json:"data_key"`
	Source    string       `json:"source"`
	CNPJ      string       `json:"cnpj"`
	Value     *string      `json:"value_snapshot"`
	FetchedAt clock.Moment `json:"fetched_at"`
	AppliedBy *string      `json:"applied_by"`
	AppliedAt clock.Moment `json:"applied_at"`
}

func fieldSources(ctx context.Context, id string) ([]fieldSource, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found fieldSource, err error) {
		err = row.Scan(&found.Field, &found.Item, &found.Source, &found.CNPJ, &found.Value, &found.FetchedAt, &found.AppliedBy, &found.AppliedAt)
		found.CNPJ = formatCNPJ(found.CNPJ)
		return found, err
	}, "SELECT field_key, data_key, source, source_reference, value_snapshot, fetched_at, applied_by, applied_at FROM enrichment_field_sources "+
		"WHERE record_type = ? AND record_id = ? ORDER BY field_key", company, id)
}

type totals struct {
	Lookups int64 `json:"lookups_total"`
	Sources int64 `json:"field_sources_total"`
}

func counted(ctx context.Context) (any, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found totals, err error) {
		return found, row.Scan(&found.Lookups, &found.Sources)
	}, "SELECT (SELECT COUNT(*) FROM enrichment_lookups), (SELECT COUNT(*) FROM enrichment_field_sources)")
}

func purge(ctx context.Context, tx *database.Tx) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM enrichment_field_sources"); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM enrichment_lookups")
	return err
}
