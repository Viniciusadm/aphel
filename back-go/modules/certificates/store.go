package certificates

import (
	"context"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

const (
	certificatesTable = "certificates"
	mostListed        = 1000
	mostExpiring      = 500
)

type certificate struct {
	ID                  string       `db:"id,key"`
	RecordType          string       `db:"record_type,fixed"`
	RecordID            string       `db:"record_id,fixed"`
	Kind                string       `db:"kind"`
	Holder              string       `db:"holder_name"`
	Document            *string      `db:"holder_document"`
	Responsible         *string      `db:"responsible_name"`
	ResponsibleDocument *string      `db:"responsible_document"`
	ResponsibleBirth    *time.Time   `db:"responsible_birth"`
	Issuer              string       `db:"issuer"`
	Serial              string       `db:"serial"`
	Fingerprint         string       `db:"fingerprint"`
	NotBefore           time.Time    `db:"not_before"`
	NotAfter            time.Time    `db:"not_after"`
	Chain               []string     `db:"chain"`
	NotifiedDays        *int         `db:"notified_days"`
	CreatedBy           *string      `db:"created_by,fixed"`
	CreatedAt           clock.Moment `db:"created_at"`
	UpdatedAt           clock.Moment `db:"updated_at"`
}

var stored = table.New[certificate](certificatesTable)

func (c *certificate) record() change.Ref { return change.Ref{Type: c.RecordType, ID: c.RecordID} }

func findOf(ctx context.Context, of change.Ref) (*certificate, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return stored.First(ctx, db, "WHERE record_type = ? AND record_id = ?", of.Type, of.ID)
}

func everyCertificate(ctx context.Context) ([]certificate, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return stored.Select(ctx, db, "ORDER BY not_after, holder_name LIMIT ?", mostListed)
}

func expiringUntil(ctx context.Context, limit time.Time) ([]certificate, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return stored.Select(ctx, db, "WHERE not_after <= ? ORDER BY not_after LIMIT ?", limit, mostExpiring)
}

func holdersAmong(ctx context.Context, kind string) (map[string]bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := database.All(ctx, db, database.Value[string], "SELECT record_id FROM certificates WHERE record_type = ?", kind)
	holders := make(map[string]bool, len(ids))
	for _, id := range ids {
		holders[id] = true
	}
	return holders, err
}

func countAll(ctx context.Context) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM certificates")
	if err != nil {
		return 0, err
	}
	return *total, nil
}

func markNotified(ctx context.Context, tx *database.Tx, id string, days int) error {
	_, err := database.Exec(ctx, tx, "UPDATE certificates SET notified_days = ? WHERE id = ?", days, id)
	return err
}

func dropOf(ctx context.Context, tx *database.Tx, of change.Ref) (id *string, err error) {
	id, err = database.First(ctx, tx, database.Value[string], "SELECT id FROM certificates WHERE record_type = ? AND record_id = ?", of.Type, of.ID)
	if err != nil || id == nil {
		return nil, err
	}
	_, err = database.Exec(ctx, tx, "DELETE FROM certificates WHERE id = ?", *id)
	return id, err
}

func purge(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM certificates")
	return err
}
