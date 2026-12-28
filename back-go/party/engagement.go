package party

import (
	"context"

	"aphel/contracts/email"
	"aphel/database"
	"aphel/tenant"
)

func Engagement(kind, table string) *email.EngagementProjection {
	return &email.EngagementProjection{RecordType: kind, Refresh: func(ctx context.Context, id string, read func(context.Context, *database.Tx) (*email.Engagement, error)) error {
		db, err := tenant.DB(ctx)
		if err != nil {
			return err
		}
		return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			found, err := database.First(ctx, tx, database.Value[string], "SELECT id FROM "+database.Quote(table)+" WHERE id = ? FOR UPDATE", id)
			if err != nil || found == nil {
				return err
			}
			known, err := read(ctx, tx)
			if err != nil {
				return err
			}
			_, err = database.Exec(ctx, tx, "UPDATE "+database.Quote(table)+" SET last_contacted_at = ?, last_email_received_at = ?, last_email_sent_at = ?, "+
				"interaction_count = ?, last_contacted_by = ?, updated_at = updated_at WHERE id = ?",
				known.LastContactedAt, known.LastReceivedAt, known.LastSentAt, known.Interactions, known.LastContactedBy, id)
			return err
		})
	}}
}
