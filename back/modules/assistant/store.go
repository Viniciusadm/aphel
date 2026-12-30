package assistant

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
)

const (
	pendingOpen      = "open"
	pendingDone      = "done"
	pendingCancelled = "cancelled"

	linkColumns = "id, user_id, chat_id, chat_name, context_from, created_at"
)

type connectedBot struct {
	ID          string       `json:"-"`
	Username    string       `json:"username"`
	Name        string       `json:"name"`
	ConnectedAt clock.Moment `json:"connected_at"`
}

type link struct {
	ID          string       `json:"id"`
	User        string       `json:"-"`
	Chat        string       `json:"-"`
	ChatName    *string      `json:"chat_name"`
	ContextFrom time.Time    `json:"-"`
	CreatedAt   clock.Moment `json:"created_at"`
}

type line struct {
	inbound bool
	body    string
}

type proposal struct {
	id      string
	tool    string
	input   json.RawMessage
	summary string
}

type member struct{ id, name, email string }

func storedBot(ctx context.Context) (*connectedBot, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found connectedBot, err error) {
		return found, row.Scan(&found.ID, &found.Username, &found.Name, &found.ConnectedAt)
	}, "SELECT bot_id, username, name, connected_at FROM assistant_telegram WHERE id = 1")
}

func saveBot(ctx context.Context, tx *database.Tx, bot *connectedBot, by string) error {
	_, err := database.Exec(ctx, tx, `INSERT INTO assistant_telegram (id, bot_id, username, name, connected_by, connected_at) VALUES (1, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE bot_id = VALUES(bot_id), username = VALUES(username), name = VALUES(name),
		connected_by = VALUES(connected_by), connected_at = VALUES(connected_at)`, bot.ID, bot.Username, bot.Name, by, bot.ConnectedAt)
	return err
}

func deleteBot(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM assistant_telegram WHERE id = 1")
	return err
}

func linkWith(ctx context.Context, condition, value string) (*link, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found link, err error) {
		return found, row.Scan(&found.ID, &found.User, &found.Chat, &found.ChatName, &found.ContextFrom, &found.CreatedAt)
	}, "SELECT "+linkColumns+" FROM assistant_links WHERE "+condition, value)
}

func linkOfChat(ctx context.Context, chat string) (*link, error) {
	return linkWith(ctx, "chat_id = ?", chat)
}

func linkOfUser(ctx context.Context, user string) (*link, error) {
	return linkWith(ctx, "user_id = ?", user)
}

func saveLink(ctx context.Context, user, chat string, chatName *string, now time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := database.Exec(ctx, tx, "DELETE FROM assistant_links WHERE chat_id = ? OR user_id = ?", chat, user); err != nil {
			return err
		}
		_, err := database.Exec(ctx, tx, "INSERT INTO assistant_links ("+linkColumns+") VALUES (?, ?, ?, ?, ?, ?)", clock.NewID(), user, chat, chatName, now, now)
		return err
	})
}

func execute(ctx context.Context, statement string, arguments ...any) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return database.Exec(ctx, db, statement, arguments...)
}

func deleteLink(ctx context.Context, id, user string) (bool, error) {
	deleted, err := execute(ctx, "DELETE FROM assistant_links WHERE id = ? AND user_id = ?", id, user)
	return deleted > 0, err
}

func restartContext(ctx context.Context, id string, now time.Time) error {
	_, err := execute(ctx, "UPDATE assistant_links SET context_from = ? WHERE id = ?", now, id)
	return err
}

func addLine(ctx context.Context, link string, inbound bool, body string, at time.Time) error {
	_, err := execute(ctx, "INSERT INTO assistant_messages (id, link_id, inbound, body, created_at) VALUES (?, ?, ?, ?, ?)", clock.NewID(), link, inbound, body, at)
	return err
}

func recentLines(ctx context.Context, known *link, limit int) ([]line, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	lines, err := database.All(ctx, db, func(row database.Row) (found line, err error) {
		return found, row.Scan(&found.inbound, &found.body)
	}, "SELECT inbound, body FROM assistant_messages WHERE link_id = ? AND created_at >= ? ORDER BY created_at DESC, id DESC LIMIT ?", known.ID, known.ContextFrom, limit)
	slices.Reverse(lines)
	return lines, err
}

func saveCode(ctx context.Context, hash, user string, expires time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := database.Exec(ctx, tx, "DELETE FROM assistant_link_codes WHERE user_id = ? OR expires_at < ?", user, clock.Now()); err != nil {
			return err
		}
		_, err := database.Exec(ctx, tx, "INSERT INTO assistant_link_codes (code_hash, user_id, expires_at) VALUES (?, ?, ?)", hash, user, expires)
		return err
	})
}

func takeCode(ctx context.Context, hash string, now time.Time) (owner *string, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return owner, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		owner, err = database.First(ctx, tx, database.Value[string], "SELECT user_id FROM assistant_link_codes WHERE code_hash = ? AND expires_at > ? FOR UPDATE", hash, now)
		if err == nil {
			_, err = database.Exec(ctx, tx, "DELETE FROM assistant_link_codes WHERE code_hash = ?", hash)
		}
		return err
	})
}

const cancelOpen = "UPDATE assistant_pending SET status = 'cancelled' WHERE link_id = ? AND status = 'open'"

func openProposal(ctx context.Context, link string, made *proposal, expires time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := database.Exec(ctx, tx, cancelOpen, link); err != nil {
			return err
		}
		_, err := database.Exec(ctx, tx, "INSERT INTO assistant_pending (id, link_id, tool, input, summary, status, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			made.id, link, made.tool, string(made.input), made.summary, pendingOpen, expires)
		return err
	})
}

func cancelProposals(ctx context.Context, link string) error {
	_, err := execute(ctx, cancelOpen, link)
	return err
}

func settle(ctx context.Context, id, link, status string, now time.Time) (made *proposal, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return made, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		made, err = database.First(ctx, tx, func(row database.Row) (found proposal, err error) {
			var input []byte
			err = row.Scan(&found.id, &found.tool, &input)
			found.input = input
			return found, err
		}, "SELECT id, tool, input FROM assistant_pending WHERE id = ? AND link_id = ? AND status = ? AND expires_at > ? FOR UPDATE", id, link, pendingOpen, now)
		if err != nil || made == nil {
			return err
		}
		_, err = database.Exec(ctx, tx, "UPDATE assistant_pending SET status = ? WHERE id = ?", status, id)
		return err
	})
}

func activeMembers(ctx context.Context) (members, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found member, err error) {
		return found, row.Scan(&found.id, &found.name, &found.email)
	}, "SELECT id, display_name, email FROM users WHERE status = 'active' ORDER BY display_name")
}

func nameOf(ctx context.Context, user string) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	name, err := database.First(ctx, db, database.Value[string], "SELECT display_name FROM users WHERE id = ?", user)
	if name == nil {
		return "", err
	}
	return *name, err
}
