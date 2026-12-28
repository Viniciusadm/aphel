package bots

import (
	"context"
	"encoding/json"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

const (
	recentSessions       = 50
	conversationSessions = 20
	expiryBatch          = 200
)

var (
	flows    = table.New[flow]("bot_flows")
	sessions = table.New[session]("bot_sessions")
)

func allFlows(ctx context.Context) ([]flow, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return flows.Select(ctx, db, "ORDER BY position, name")
}

func findFlow(ctx context.Context, id string) (*flow, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return flows.Find(ctx, db, id)
}

func nameTaken(ctx context.Context, name, except string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM bot_flows WHERE name = ? AND id <> ?", name, except)
}

func updateFlow(ctx context.Context, tx *database.Tx, saved *flow) (current bool, err error) {
	channels, err := database.JSON(saved.ChannelIDs)
	if err != nil {
		return false, err
	}
	content, err := database.JSON(saved.Definition)
	if err != nil {
		return false, err
	}
	changed, err := database.Exec(ctx, tx,
		"UPDATE bot_flows SET name = ?, channel_ids = ?, definition = ?, position = ?, enabled = ?, version = version + 1 WHERE id = ? AND version = ?",
		saved.Name, channels, content, saved.Position, saved.Enabled, saved.ID, saved.Version)
	return changed > 0, err
}

func deleteFlow(ctx context.Context, tx *database.Tx, id string) (found bool, err error) {
	changed, err := database.Exec(ctx, tx, "DELETE FROM bot_flows WHERE id = ?", id)
	return changed > 0, err
}

func activeSession(ctx context.Context, tx *database.Tx, conversation string) (*session, error) {
	return sessions.First(ctx, tx, "WHERE conversation_id = ? AND status = ? ORDER BY started_at DESC LIMIT 1 FOR UPDATE", conversation, active)
}

func expiredConversations(ctx context.Context, now time.Time) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string],
		"SELECT conversation_id FROM bot_sessions WHERE status = ? AND expires_at < ? ORDER BY expires_at LIMIT ?", active, now, expiryBatch)
}

func newestSessions(ctx context.Context) ([]session, error) {
	return sessionsWithSteps(ctx, "ORDER BY started_at DESC LIMIT ?", recentSessions)
}

func sessionsOf(ctx context.Context, conversation string) ([]session, error) {
	return sessionsWithSteps(ctx, "WHERE conversation_id = ? ORDER BY started_at DESC LIMIT ?", conversation, conversationSessions)
}

func sessionsWithSteps(ctx context.Context, rest string, arguments ...any) ([]session, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := sessions.Select(ctx, db, rest, arguments...)
	if err != nil || len(found) == 0 {
		return []session{}, err
	}
	places, ids := make(map[string]int, len(found)), make([]string, len(found))
	for index := range found {
		found[index].Steps = []step{}
		places[found[index].ID], ids[index] = index, found[index].ID
	}
	steps, err := database.All(ctx, db, scanStep,
		"SELECT session_id, position, kind, input, output, created_at FROM bot_session_steps WHERE session_id IN ("+database.Marks(len(ids))+") ORDER BY session_id, position",
		database.Arguments(ids)...)
	for _, one := range steps {
		owner := &found[places[one.session]]
		owner.Steps = append(owner.Steps, one)
	}
	return found, err
}

func scanStep(row database.Row) (found step, err error) {
	var output database.Stored[json.RawMessage]
	err = row.Scan(&found.session, &found.Position, &found.Kind, &found.Input, &output, &found.CreatedAt)
	found.Output = output.Value
	return found, err
}

func answered(ctx context.Context, tx *database.Tx, message string) (bool, error) {
	return database.Exists(ctx, tx, "SELECT 1 FROM bot_session_steps WHERE message_id = ?", message)
}

func addStep(ctx context.Context, tx *database.Tx, sessionID, kind string, message, input *string, output any) error {
	var content *string
	if output != nil {
		written, err := database.JSON(output)
		if err != nil {
			return err
		}
		content = &written
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO bot_session_steps (id, session_id, position, kind, message_id, input, output) "+
		"SELECT ?, ?, COALESCE(MAX(position), 0) + 1, ?, ?, ?, ? FROM bot_session_steps WHERE session_id = ?",
		clock.NewID(), sessionID, kind, message, input, content, sessionID)
	return err
}
