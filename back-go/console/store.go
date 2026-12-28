package console

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/fault"
)

const operatorColumns = "o.id, o.email, o.display_name, o.status, o.last_login_at, o.created_at"

type Operator struct {
	ID          string        `json:"id"`
	Email       string        `json:"email"`
	Name        string        `json:"display_name"`
	Status      string        `json:"status"`
	LastLoginAt *clock.Moment `json:"last_login_at"`
	CreatedAt   clock.Moment  `json:"created_at"`
}

func (o *Operator) targets(others ...any) []any {
	return append(others, &o.ID, &o.Email, &o.Name, &o.Status, &o.LastLoginAt, &o.CreatedAt)
}

func scanOperator(row database.Row) (found Operator, err error) {
	return found, row.Scan(found.targets()...)
}

type credentials struct {
	hash        string
	failures    int
	lockedUntil *time.Time
	operator    Operator
}

type session struct {
	id       string
	seenAt   time.Time
	operator Operator
}

type operators struct{ db *database.DB }

func (o operators) list(ctx context.Context) ([]Operator, error) {
	return database.All(ctx, o.db, scanOperator,
		"SELECT "+operatorColumns+" FROM operators o ORDER BY o.status = 'deactivated', o.display_name")
}

func (o operators) find(ctx context.Context, id string) (*Operator, error) {
	found, err := database.First(ctx, o.db, scanOperator, "SELECT "+operatorColumns+" FROM operators o WHERE o.id = ?", id)
	if err == nil && found == nil {
		err = noOperator()
	}
	return found, err
}

func noOperator() error {
	return fault.New(fault.NotFound, "operator_not_found", "the operator was not found")
}

func (o operators) insert(ctx context.Context, email, name, status, hash string, invitation *string, expires *time.Time) (*Operator, error) {
	id := clock.NewID()
	_, err := database.Exec(ctx, o.db,
		"INSERT INTO operators (id, email, password_hash, display_name, status, invite_token_hash, invite_expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		id, email, hash, name, status, invitation, expires)
	if database.Duplicated(err) {
		return nil, fault.New(fault.Conflict, "operator_email_taken", "another operator uses this email")
	}
	if err != nil {
		return nil, err
	}
	return o.find(ctx, id)
}

func (o operators) credentials(ctx context.Context, email string) (*credentials, error) {
	return database.First(ctx, o.db, func(row database.Row) (found credentials, err error) {
		return found, row.Scan(found.operator.targets(&found.hash, &found.failures, &found.lockedUntil)...)
	}, "SELECT o.password_hash, o.failed_logins, o.locked_until, "+operatorColumns+" FROM operators o WHERE o.email = ?", email)
}

func (o operators) update(ctx context.Context, id, assignments string, values ...any) (bool, error) {
	changed, err := database.Exec(ctx, o.db, "UPDATE operators SET "+assignments, append(values, id)...)
	return changed > 0, err
}

func (o operators) live(ctx context.Context, digest string) (*session, error) {
	return database.First(ctx, o.db, func(row database.Row) (found session, err error) {
		return found, row.Scan(found.operator.targets(&found.id, &found.seenAt)...)
	}, "SELECT s.id, s.last_seen_at, "+operatorColumns+" FROM operator_sessions s JOIN operators o ON o.id = s.operator_id"+
		" WHERE s.token_hash = ? AND s.revoked_at IS NULL AND s.expires_at > UTC_TIMESTAMP(6) AND o.status = 'active'", digest)
}

func (o operators) touch(ctx context.Context, id string) error {
	_, err := database.Exec(ctx, o.db, "UPDATE operator_sessions SET last_seen_at = UTC_TIMESTAMP(6) WHERE id = ?", id)
	return err
}

func (o operators) revoke(ctx context.Context, digest string) error {
	_, err := database.Exec(ctx, o.db,
		"UPDATE operator_sessions SET revoked_at = UTC_TIMESTAMP(6) WHERE token_hash = ? AND revoked_at IS NULL", digest)
	return err
}

func (o operators) revokeAll(ctx context.Context, operatorID, except string) error {
	_, err := database.Exec(ctx, o.db,
		"UPDATE operator_sessions SET revoked_at = UTC_TIMESTAMP(6) WHERE operator_id = ? AND revoked_at IS NULL AND id <> ?", operatorID, except)
	return err
}

func (o operators) invited(ctx context.Context, digest string) (*Operator, error) {
	found, err := database.First(ctx, o.db, scanOperator, "SELECT "+operatorColumns+" FROM operators o"+
		" WHERE o.invite_token_hash = ? AND o.status = 'invited' AND o.invite_expires_at > UTC_TIMESTAMP(6)", digest)
	if err == nil && found == nil {
		err = fault.New(fault.NotFound, "operator_invitation_invalid", "this invitation link is invalid or expired")
	}
	return found, err
}
