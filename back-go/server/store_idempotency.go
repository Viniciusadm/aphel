package server

import (
	"context"
	"log/slog"

	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

func (k keyedRequest) begin(ctx context.Context) (*storedAnswer, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	for range beginAttempts {
		started, err := k.start(ctx, db)
		if err != nil || started {
			return nil, err
		}
		found, err := database.First(ctx, db, func(row database.Row) (found storedAnswer, err error) {
			return found, row.Scan(&found.hash, &found.status, &found.contentType, &found.body)
		}, "SELECT request_hash, response_status, response_content_type, response_body FROM idempotency_keys WHERE scope_hash = ? AND idempotency_key = ?", k.scope, k.key)
		if err != nil {
			return nil, err
		}
		if found == nil {
			continue
		}
		if found.hash != k.hash {
			return nil, fault.New(fault.Validation, CodeKeyReused, "this Idempotency-Key was already used with a different request")
		}
		if found.status != nil {
			return found, nil
		}
		break
	}
	return nil, fault.New(fault.Conflict, CodeKeyInProcess, "a request with this Idempotency-Key is still being processed; retry later")
}

func (k keyedRequest) start(ctx context.Context, db *database.DB) (bool, error) {
	now := clock.Now()
	expires := now.Add(keyRetention)
	_, err := database.Exec(ctx, db, "INSERT INTO idempotency_keys (scope_hash, idempotency_key, request_hash, started_at, expires_at) VALUES (?, ?, ?, ?, ?)",
		k.scope, k.key, k.hash, now, expires)
	if !database.Duplicated(err) {
		return err == nil, err
	}
	reclaimed, err := database.Exec(ctx, db, "UPDATE idempotency_keys SET request_hash = ?, response_status = NULL, response_content_type = NULL, response_body = NULL, "+
		"started_at = ?, completed_at = NULL, expires_at = ? WHERE scope_hash = ? AND idempotency_key = ? "+
		"AND (expires_at <= ? OR (response_status IS NULL AND started_at <= ? AND request_hash = ?))",
		k.hash, now, expires, k.scope, k.key, now, now.Add(-inProgressLimit), k.hash)
	return reclaimed == 1, err
}

func (k keyedRequest) complete(ctx context.Context, answer *capture) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	var kind *string
	if written := answer.Header().Get("Content-Type"); written != "" {
		kind = &written
	}
	_, err = database.Exec(ctx, db, "UPDATE idempotency_keys SET response_status = ?, response_content_type = ?, response_body = ?, completed_at = ? "+
		"WHERE scope_hash = ? AND idempotency_key = ? AND request_hash = ? AND response_status IS NULL",
		answer.status, kind, answer.body.Bytes(), clock.Now(), k.scope, k.key, k.hash)
	return err
}

func (k keyedRequest) release(ctx context.Context) {
	db, err := tenant.DB(ctx)
	if err == nil {
		_, err = database.Exec(ctx, db, "DELETE FROM idempotency_keys WHERE scope_hash = ? AND idempotency_key = ? AND request_hash = ? AND response_status IS NULL", k.scope, k.key, k.hash)
	}
	if err != nil {
		slog.WarnContext(ctx, "could not release the idempotency key", "error", err)
	}
}
