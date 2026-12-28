package tickets

import (
	"context"
	"time"

	"aphel/database"
	"aphel/tenant"
)

func nextNumber(ctx context.Context, tx *database.Tx) (int64, error) {
	if _, err := database.Exec(ctx, tx, "UPDATE ticket_sequence SET next_number = LAST_INSERT_ID(next_number + 1) WHERE id = 1"); err != nil {
		return 0, err
	}
	next, err := database.First(ctx, tx, database.Value[int64], "SELECT LAST_INSERT_ID()")
	if err != nil || next == nil {
		return 0, err
	}
	return *next - 1, nil
}

type standing struct {
	kind    string
	root    *string
	team    *string
	company *string
	person  *string
	deleted bool
}

func standingOf(ctx context.Context, tx *database.Tx, id string) (*standing, error) {
	if id == "" {
		return nil, nil
	}
	return database.First(ctx, tx, func(row database.Row) (found standing, err error) {
		return found, row.Scan(&found.kind, &found.root, &found.team, &found.company, &found.person, &found.deleted)
	}, "SELECT kind, root_id, team_id, organization_id, requester_id, deleted_at IS NOT NULL FROM tickets WHERE id = ?", id)
}

type mark string

const (
	markResolved mark = "resolved_at = COALESCE(resolved_at, ?), closed_at = NULL"
	markCanceled mark = "closed_at = COALESCE(closed_at, ?)"
	markReopened mark = "resolved_at = NULL, closed_at = NULL, reopened_count = reopened_count + 1"
)

func markStage(ctx context.Context, tx *database.Tx, id string, reached mark, at time.Time) error {
	arguments := []any{at, id}
	if reached == markReopened {
		arguments = arguments[1:]
	}
	_, err := database.Exec(ctx, tx, "UPDATE tickets SET "+string(reached)+" WHERE id = ?", arguments...)
	return err
}

func numbered(ctx context.Context, number int64) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	id, err := database.First(ctx, db, database.Value[string], "SELECT id FROM tickets WHERE number = ? AND deleted_at IS NULL", number)
	if err != nil || id == nil {
		return "", err
	}
	return *id, nil
}

func resolvedAt(ctx context.Context, id string) (*time.Time, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	at, err := database.First(ctx, db, database.Value[*time.Time], "SELECT resolved_at FROM tickets WHERE id = ? AND deleted_at IS NULL", id)
	if err != nil || at == nil {
		return nil, err
	}
	return *at, nil
}

func markFirstResponse(ctx context.Context, tx *database.Tx, id string, at time.Time) (bool, error) {
	changed, err := database.Exec(ctx, tx, "UPDATE tickets SET first_response_at = ? WHERE id = ? AND first_response_at IS NULL", at, id)
	return changed > 0, err
}

type taskLink struct {
	service string
	key     string
	task    *string
	forAI   bool
}

func taskLinks(ctx context.Context, ticket string) ([]taskLink, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found taskLink, err error) {
		return found, row.Scan(&found.service, &found.key, &found.task, &found.forAI)
	}, "SELECT service_id, template_key, task_id, ai_can_complete FROM ticket_service_tasks WHERE ticket_id = ? ORDER BY created_at, template_key", ticket)
}

func reserveTask(ctx context.Context, ticket string, link *taskLink) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	added, err := database.Exec(ctx, db, "INSERT IGNORE INTO ticket_service_tasks (ticket_id, service_id, template_key, ai_can_complete) VALUES (?, ?, ?, ?)",
		ticket, link.service, link.key, link.forAI)
	return added > 0, err
}

func settleTask(ctx context.Context, ticket string, link *taskLink) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	const reserved = " WHERE ticket_id = ? AND service_id = ? AND template_key = ?"
	if link.task == nil {
		_, err = database.Exec(ctx, db, "DELETE FROM ticket_service_tasks"+reserved, ticket, link.service, link.key)
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE ticket_service_tasks SET task_id = ?"+reserved, *link.task, ticket, link.service, link.key)
	return err
}

type transferred struct {
	transfer string
	ticket   string
	team     *string
	owner    *string
	target   *string
	undone   bool
}

func keepTransfer(ctx context.Context, made *transferred) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, `INSERT IGNORE INTO ticket_transfers (transfer_id, ticket_id, previous_team_id, previous_owner_id, team_id, undone)
		VALUES (?, ?, ?, ?, ?, ?)`, made.transfer, made.ticket, made.team, made.owner, made.target, made.undone)
	return err
}

func findTransfer(ctx context.Context, transfer, ticket string) (*transferred, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found transferred, err error) {
		found.transfer, found.ticket = transfer, ticket
		return found, row.Scan(&found.team, &found.owner, &found.target, &found.undone)
	}, "SELECT previous_team_id, previous_owner_id, team_id, undone FROM ticket_transfers WHERE transfer_id = ? AND ticket_id = ?", transfer, ticket)
}

func undoTransfer(ctx context.Context, transfer, ticket string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE ticket_transfers SET undone = 1 WHERE transfer_id = ? AND ticket_id = ?", transfer, ticket)
	return err
}
