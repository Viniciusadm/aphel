package bots

import (
	"context"
	"encoding/json"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
)

type outcome string

const (
	active   outcome = "active"
	resolved outcome = "resolved"
	handoff  outcome = "handoff"
	expired  outcome = "expired"
	released outcome = "released"

	inMenu  = "menu"
	inAgent = "agent"
)

type state struct {
	Mode    string  `json:"mode"`
	Menu    string  `json:"menu"`
	AgentID *string `json:"agent_id"`
	Goal    *string `json:"goal"`
	Misses  uint8   `json:"misses"`
}

type session struct {
	ID             string       `json:"id" db:"id,key"`
	FlowID         string       `json:"flow_id" db:"flow_id,fixed"`
	FlowName       string       `json:"flow_name" db:"flow_name,fixed"`
	ConversationID string       `json:"conversation_id" db:"conversation_id,fixed"`
	PartyType      *string      `json:"-" db:"party_type,fixed"`
	PartyID        *string      `json:"-" db:"party_id,fixed"`
	ProfileKey     *string      `json:"profile_key" db:"profile_key,fixed"`
	State          state        `json:"-" db:"state"`
	Status         outcome      `json:"status" db:"status"`
	Note           *string      `json:"outcome_note" db:"outcome_note"`
	StartedAt      clock.Exact  `json:"started_at" db:"started_at,fixed"`
	LastActivityAt clock.Moment `json:"-" db:"last_activity_at"`
	ExpiresAt      clock.Moment `json:"-" db:"expires_at"`
	EndedAt        *clock.Exact `json:"ended_at" db:"ended_at"`
	Steps          []step       `json:"steps"`
}

type step struct {
	session   string
	Position  int             `json:"position"`
	Kind      string          `json:"kind"`
	Input     *string         `json:"input"`
	Output    json.RawMessage `json:"output"`
	CreatedAt clock.Exact     `json:"created_at"`
}

func (s *session) end(as outcome, at time.Time) {
	s.Status, s.EndedAt = as, clock.OptionalExact(&at)
}

func transact(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func recent(ctx context.Context) ([]session, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	return newestSessions(ctx)
}

func inConversation(ctx context.Context, conversation string) ([]session, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(conversation)
	if !valid {
		return []session{}, nil
	}
	return sessionsOf(ctx, id)
}

func endSession(ctx context.Context, conversation string, as outcome, release bool) error {
	ended := false
	err := transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		current, err := activeSession(ctx, tx, conversation)
		if err != nil || current == nil {
			return err
		}
		now := clock.Now()
		current.end(as, now)
		current.LastActivityAt, ended = clock.Moment{Time: now}, true
		if err := addStep(ctx, tx, current.ID, string(as), nil, nil, nil); err != nil {
			return err
		}
		return sessions.Update(ctx, tx, current)
	})
	if err != nil || !ended || !release {
		return err
	}
	inbox, err := inboxOf(ctx)
	if err != nil {
		return err
	}
	_, err = inbox.Release(ctx, conversation, key, as == expired)
	return err
}
