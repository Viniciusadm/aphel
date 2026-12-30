package outgoing

import (
	"context"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/httpapi"
	"aphel/system"
	"aphel/table"
	"aphel/tenant"
)

var (
	endpointRows = table.New[Endpoint]("webhook_endpoints")
	deliveryRows = table.New[Delivery]("webhook_deliveries")
)

const newestFirst = " ORDER BY webhook_endpoints.created_at DESC, webhook_endpoints.id DESC"

func selectEndpoints(ctx context.Context, condition string) ([]Endpoint, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return endpointRows.Select(ctx, db, condition+newestFirst)
}

func allEndpoints(ctx context.Context) ([]Endpoint, error) { return selectEndpoints(ctx, "") }

func activeEndpoints(ctx context.Context) ([]Endpoint, error) {
	return selectEndpoints(ctx, "WHERE webhook_endpoints.is_active = TRUE")
}

func findEndpoint(ctx context.Context, id string) (*Endpoint, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return endpointRows.Find(ctx, db, id)
}

func countEndpoints(ctx context.Context) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM webhook_endpoints")
	if err != nil || total == nil {
		return 0, err
	}
	return *total, nil
}

func (e *Endpoint) worked(ctx context.Context, tx *database.Tx, at moment) error {
	_, err := database.Exec(ctx, tx, "UPDATE webhook_endpoints SET consecutive_failures = 0, last_delivery_at = ?, last_success_at = ? WHERE id = ?", at, at, e.ID)
	return err
}

func (e *Endpoint) failed(ctx context.Context, tx *database.Tx, at moment, counts bool) (int, error) {
	added := 0
	if counts {
		added = 1
	}
	_, err := database.Exec(ctx, tx, "UPDATE webhook_endpoints SET consecutive_failures = consecutive_failures + ?, last_delivery_at = ? WHERE id = ?", added, at, e.ID)
	if err != nil || !counts {
		return 0, err
	}
	total, err := database.First(ctx, tx, database.Value[int], "SELECT consecutive_failures FROM webhook_endpoints WHERE id = ?", e.ID)
	if err != nil || total == nil {
		return 0, err
	}
	return *total, nil
}

func (e *Endpoint) stop(ctx context.Context, tx *database.Tx, at moment) (bool, error) {
	changed, err := database.Exec(ctx, tx, "UPDATE webhook_endpoints SET is_active = FALSE, disabled_reason = ?, disabled_at = ?, updated_at = ? WHERE id = ? AND is_active = TRUE",
		failures, at, at, e.ID)
	return changed > 0, err
}

func settingsManagers(ctx context.Context, tx *database.Tx) ([]string, error) {
	return database.All(ctx, tx, database.Value[string], "SELECT DISTINCT u.id FROM users u JOIN roles r ON r.id = u.role_id "+
		"LEFT JOIN role_permissions rp ON rp.permission = ? AND (rp.role_id = r.id OR rp.role_id IN (SELECT ar.role_id FROM user_additional_roles ar WHERE ar.user_id = u.id)) "+
		"WHERE u.status = 'active' AND ((r.is_system = TRUE AND r.`key` = 'admin') OR rp.role_id IS NOT NULL)", access.SettingsManage)
}

func roleOf(ctx context.Context, user *string) (*string, error) {
	if user == nil {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, database.Value[string], "SELECT r.`key` FROM users u JOIN roles r ON r.id = u.role_id WHERE u.id = ? AND u.status = 'active'", *user)
}

func (d *Delivery) insert(ctx context.Context, tx *database.Tx) (bool, error) {
	added, err := database.Exec(ctx, tx, "INSERT IGNORE INTO webhook_deliveries (id, endpoint_id, event_id, event_type, trigger_kind, dedupe_key, redelivery_of, body, "+
		"status, attempts, max_attempts, next_attempt_at, requested_by, created_at) VALUES ("+database.Marks(14)+")",
		d.ID, d.EndpointID, d.EventID, d.EventType, d.Trigger, d.DedupeKey, d.RedeliveryOf, d.Body,
		d.Status, d.Attempts, d.MaxAttempts, d.NextAttemptAt, d.RequestedBy, d.CreatedAt)
	return added > 0, err
}

func (d *Delivery) record(ctx context.Context, q database.Querier) error {
	_, err := database.Exec(ctx, q, "UPDATE webhook_deliveries SET status = ?, attempts = ?, last_attempt_at = ?, next_attempt_at = ?, response_status = ?, response_body = ?, "+
		"duration_ms = ?, error = ?, completed_at = ? WHERE id = ?",
		d.Status, d.Attempts, d.LastAttemptAt, d.NextAttemptAt, d.ResponseStatus, d.ResponseBody, d.Duration, d.Error, d.CompletedAt, d.ID)
	return err
}

func findDelivery(ctx context.Context, endpoint, id string) (*Delivery, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return deliveryRows.First(ctx, db, "WHERE endpoint_id = ? AND id = ?", endpoint, id)
}

func findDeliveries(ctx context.Context, endpoint, wanted string, page httpapi.Page) ([]Delivery, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	chosen := func(statement *database.Statement) *database.Statement {
		statement.Add(" WHERE endpoint_id = ?", endpoint)
		if wanted != "" {
			statement.Add(" AND status = ?", wanted)
		}
		return statement
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], chosen(database.NewStatement("SELECT COUNT(*) FROM webhook_deliveries")))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := deliveryRows.Where(ctx, db, chosen(database.NewStatement("")).Add(" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

func stalledDeliveries(ctx context.Context, at time.Time) ([]Delivery, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return deliveryRows.Select(ctx, db, "WHERE status = 'pending' AND next_attempt_at < ? ORDER BY next_attempt_at LIMIT ?", at.Add(-stalledMinutes*time.Minute), stalledAtOnce)
}

func purgeDeliveries(ctx context.Context, before time.Time) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return database.Exec(ctx, db, "DELETE FROM webhook_deliveries WHERE created_at < ? AND status <> 'pending' LIMIT ?", before, purgedAtOnce)
}

func Failures(ctx context.Context, since time.Time, limit int) ([]system.Failure, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (system.Failure, error) {
		var id, kind string
		var problem *string
		var answered *int
		var at time.Time
		err := row.Scan(&id, &kind, &problem, &answered, &at)
		return system.NewFailure(system.Webhook, id, kind, problem, answered, at), err
	}, "SELECT endpoint_id, event_type, error, response_status, COALESCE(completed_at, last_attempt_at, created_at) FROM webhook_deliveries "+
		"WHERE status = 'failed' AND created_at >= ? ORDER BY created_at DESC LIMIT ?", since, limit)
}
