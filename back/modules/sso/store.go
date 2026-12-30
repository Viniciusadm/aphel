package sso

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/sso"
	"aphel/database"
	"aphel/oauth"
	"aphel/tenant"
)

const (
	stateLifetime = 10 * time.Minute
	longestState  = 128
)

func (flows) Remember(ctx context.Context, provider, purpose string, userID, redirect *string) (*sso.Fresh, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	fresh := &sso.Fresh{State: oauth.RandomToken(32), Nonce: oauth.RandomToken(24), Verifier: oauth.RandomToken(48)}
	now := clock.Now()
	if _, err := database.Exec(ctx, db, "DELETE FROM sso_oauth_states WHERE expires_at < ? LIMIT 500", now); err != nil {
		return nil, err
	}
	_, err = database.Exec(ctx, db, "INSERT INTO sso_oauth_states (id, provider_key, purpose, state_hash, nonce, code_verifier, user_id, redirect_path, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		clock.NewID(), provider, purpose, oauth.Hash(fresh.State), fresh.Nonce, fresh.Verifier, userID, redirect, now.Add(stateLifetime))
	return fresh, err
}

type keptState struct {
	id      string
	state   sso.State
	expires time.Time
}

func consume(ctx context.Context, provider, state string) (*sso.State, error) {
	if state == "" || len(state) > longestState {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var kept *keptState
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		kept, err = database.First(ctx, tx, func(row database.Row) (one keptState, err error) {
			return one, row.Scan(&one.id, &one.state.Purpose, &one.state.Nonce, &one.state.Verifier, &one.state.UserID, &one.state.Redirect, &one.expires)
		}, "SELECT id, purpose, nonce, code_verifier, user_id, redirect_path, expires_at FROM sso_oauth_states WHERE provider_key = ? AND state_hash = ? FOR UPDATE", provider, oauth.Hash(state))
		if err != nil || kept == nil {
			return err
		}
		_, err = database.Exec(ctx, tx, "DELETE FROM sso_oauth_states WHERE id = ?", kept.id)
		return err
	})
	if err != nil || kept == nil || kept.expires.Before(clock.Now()) {
		return nil, err
	}
	return &kept.state, nil
}
