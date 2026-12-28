package triage

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
)

func run(ctx context.Context, statement *database.Statement) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return database.Run(ctx, db, statement)
}

func ids(ctx context.Context, statement *database.Statement) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string], statement)
}

func claim(ctx context.Context, id string) (bool, error) {
	changed, err := run(ctx, database.NewStatement("UPDATE ticket_inbound SET status = ? WHERE id = ? AND status = ? AND deleted_at IS NULL", resolving, id, classifying))
	return changed == 1, err
}

func release(ctx context.Context, id string) error {
	_, err := run(ctx, database.NewStatement("UPDATE ticket_inbound SET status = ? WHERE id = ? AND status = ?", classifying, id, resolving))
	return err
}

func stale(ctx context.Context, before time.Time) ([]string, error) {
	return ids(ctx, database.NewStatement("SELECT id FROM ticket_inbound WHERE status IN (?, ?) AND deleted_at IS NULL AND updated_at < ? ORDER BY created_at LIMIT 100",
		classifying, resolving, before))
}

func silent(ctx context.Context, conversation string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	quiet, err := database.First(ctx, db, database.Value[bool], `SELECT t.no_reply FROM ticket_inbound i JOIN tickets t ON t.id = i.ticket_id
		WHERE i.conversation_id = ? AND i.deleted_at IS NULL AND t.deleted_at IS NULL ORDER BY i.created_at DESC LIMIT 1`, conversation)
	return quiet != nil && *quiet, err
}

func awaitingFrom(ctx context.Context, senders []string) ([]string, error) {
	if len(senders) == 0 {
		return nil, nil
	}
	return ids(ctx, database.NewStatement("SELECT id FROM ticket_inbound WHERE status = ? AND deleted_at IS NULL AND LOWER(sender) IN ", Awaiting).
		AddList(senders).Add(" LIMIT 200"))
}

func pendingFrom(ctx context.Context, pattern string) ([]string, error) {
	return ids(ctx, database.NewStatement("SELECT id FROM ticket_inbound WHERE status IN (?, ?) AND deleted_at IS NULL "+
		"AND (LOWER(sender) = ? OR (LEFT(?, 1) = '@' AND LOWER(sender) LIKE CONCAT('%', ?))) LIMIT 500", Awaiting, notTicket, pattern, pattern, pattern))
}

type senderRule struct {
	ID        string      `json:"id"`
	Pattern   string      `json:"pattern"`
	Verdict   string      `json:"verdict"`
	CreatedAt clock.Exact `json:"created_at"`
}

func verdictOn(ctx context.Context, patterns []string) (string, error) {
	found, err := ids(ctx, database.NewStatement("SELECT verdict FROM ticket_inbound_senders WHERE pattern IN ").AddList(patterns).Add(" ORDER BY LENGTH(pattern) DESC LIMIT 1"))
	if err != nil || len(found) == 0 {
		return "", err
	}
	return found[0], nil
}

func senders(ctx context.Context) ([]senderRule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found senderRule, err error) {
		return found, row.Scan(&found.ID, &found.Pattern, &found.Verdict, &found.CreatedAt)
	}, "SELECT id, pattern, verdict, created_at FROM ticket_inbound_senders ORDER BY pattern")
}

func keepSender(ctx context.Context, pattern, verdict string, author *string) error {
	_, err := run(ctx, database.NewStatement("INSERT INTO ticket_inbound_senders (id, pattern, verdict, created_by) VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE verdict = VALUES(verdict)",
		clock.NewID(), pattern, verdict, author))
	return err
}

func dropSender(ctx context.Context, id string) (bool, error) {
	removed, err := run(ctx, database.NewStatement("DELETE FROM ticket_inbound_senders WHERE id = ?", id))
	return removed == 1, err
}
