package incoming

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/httpapi"
	"aphel/table"
	"aphel/tenant"
)

const purgedAtOnce = 1000

type request struct {
	ID          string       `db:"id,key" json:"id"`
	WebhookID   string       `db:"webhook_id" json:"webhook_id"`
	ReceivedAt  clock.Moment `db:"received_at" json:"received_at"`
	IP          *string      `db:"ip" json:"ip"`
	ContentType *string      `db:"content_type" json:"content_type"`
	Size        int64        `db:"body_bytes" json:"body_bytes"`
	Truncated   bool         `db:"body_truncated" json:"body_truncated"`
	Status      status       `db:"status" json:"status"`
	Answered    int          `db:"http_status" json:"http_status"`
	Code        *string      `db:"error_code" json:"error_code"`
	Message     *string      `db:"error_message" json:"error_message"`
	Results     []outcome    `db:"results" json:"results"`
	Duration    int64        `db:"duration_ms" json:"duration_ms"`
}

type detailed struct {
	request
	Headers map[string]string `json:"headers"`
	Body    *string           `json:"body"`
}

var (
	webhookRows = table.New[Webhook]("incoming_webhooks")
	requestRows = table.New[request]("incoming_webhook_requests")
)

func allWebhooks(ctx context.Context) ([]Webhook, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return webhookRows.Select(ctx, db, "ORDER BY incoming_webhooks.created_at DESC, incoming_webhooks.id DESC")
}

func countWebhooks(ctx context.Context) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM incoming_webhooks")
	if err != nil || total == nil {
		return 0, err
	}
	return *total, nil
}

func findWebhook(ctx context.Context, id string) (*Webhook, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return webhookRows.Find(ctx, db, id)
}

func findByToken(ctx context.Context, digest string) (*Webhook, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return webhookRows.First(ctx, db, "WHERE incoming_webhooks.token_hash = ?", digest)
}

func replaceToken(ctx context.Context, tx *database.Tx, webhook *Webhook) error {
	_, err := database.Exec(ctx, tx, "UPDATE incoming_webhooks SET token_prefix = ?, token_hash = ?, updated_at = ? WHERE id = ?",
		webhook.TokenPrefix, webhook.TokenHash, webhook.UpdatedAt, webhook.ID)
	return err
}

func exec(ctx context.Context, statement string, arguments ...any) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return database.Exec(ctx, db, statement, arguments...)
}

func (w *Webhook) touch(ctx context.Context, at time.Time) error {
	_, err := exec(ctx, "UPDATE incoming_webhooks SET last_received_at = ? WHERE id = ?", at, w.ID)
	return err
}

func (w *Webhook) remember(ctx context.Context, key string, at time.Time) (isNew bool, err error) {
	added, err := exec(ctx, "INSERT IGNORE INTO incoming_webhook_replays (webhook_id, replay_key, seen_at) VALUES (?, ?, ?)", w.ID, key, at)
	return added > 0, err
}

func (w *Webhook) forget(ctx context.Context, key string) error {
	if key == "" {
		return nil
	}
	_, err := exec(ctx, "DELETE FROM incoming_webhook_replays WHERE webhook_id = ? AND replay_key = ?", w.ID, key)
	return err
}

func (d *detailed) insert(ctx context.Context) error {
	headers, err := database.JSON(d.Headers)
	if err != nil {
		return err
	}
	results, err := database.JSON(d.Results)
	if err != nil {
		return err
	}
	_, err = exec(ctx, "INSERT INTO incoming_webhook_requests (id, webhook_id, received_at, ip, content_type, headers, body, body_bytes, body_truncated, "+
		"status, http_status, error_code, error_message, results, duration_ms) VALUES ("+database.Marks(15)+")",
		d.ID, d.WebhookID, d.ReceivedAt, d.IP, d.ContentType, headers, d.Body, d.Size, d.Truncated,
		d.Status, d.Answered, d.Code, d.Message, results, d.Duration)
	return err
}

func requestsOf(ctx context.Context, webhook string, wanted requestQuery, page httpapi.Page) ([]request, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	chosen := func(statement *database.Statement) *database.Statement {
		statement.Add(" WHERE webhook_id = ?", webhook)
		if wanted.Status != nil {
			statement.Add(" AND status = ?", *wanted.Status)
		}
		return statement
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], chosen(database.NewStatement("SELECT COUNT(*) FROM incoming_webhook_requests")))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := requestRows.Where(ctx, db, chosen(database.NewStatement("")).Add(" ORDER BY received_at DESC, id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

func findRequest(ctx context.Context, webhook, id string) (*detailed, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found detailed, err error) {
		var headers database.Stored[map[string]string]
		err = row.Scan(append(requestRows.Targets(&found.request), &headers, &found.Body)...)
		found.Headers = headers.Value
		return found, err
	}, "SELECT "+requestRows.Columns()+", headers, body FROM incoming_webhook_requests WHERE webhook_id = ? AND id = ?", webhook, id)
}

func purge(ctx context.Context, statement string, before time.Time) error {
	for {
		removed, err := exec(ctx, statement, before, purgedAtOnce)
		if err != nil || removed < purgedAtOnce {
			return err
		}
	}
}

func purgeOld(ctx context.Context, now time.Time) error {
	if err := purge(ctx, "DELETE FROM incoming_webhook_replays WHERE seen_at < ? LIMIT ?", now.Add(-replayKept)); err != nil {
		return err
	}
	return purge(ctx, "DELETE FROM incoming_webhook_requests WHERE received_at < ? LIMIT ?", now.AddDate(0, 0, -requestDaysKept))
}
