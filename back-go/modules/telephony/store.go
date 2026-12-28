package telephony

import (
	"context"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/record"
	"aphel/table"
	"aphel/tenant"
)

var outcomes = table.New[outcome]("call_outcomes")

func findOutcomes(ctx context.Context, withInactive bool) ([]outcome, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	condition := "WHERE is_active = TRUE "
	if withInactive {
		condition = ""
	}
	return outcomes.Select(ctx, db, condition+"ORDER BY position, created_at")
}

func outcomeByKey(ctx context.Context, wanted string) (*outcome, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return outcomes.First(ctx, db, "WHERE `key` = ?", wanted)
}

func outcomeByID(ctx context.Context, id string) (*outcome, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return outcomes.Find(ctx, db, id)
}

func saveOrder(ctx context.Context, tx *database.Tx, ids []string, at time.Time) error {
	statement := database.NewStatement("UPDATE call_outcomes SET updated_at = ?, position = CASE id", at)
	for position, id := range ids {
		statement.Add(" WHEN ? THEN ?", id, position)
	}
	_, err := database.Run(ctx, tx, statement.Add(" ELSE position END"))
	return err
}

const selectCalls = "SELECT c.activity_id, c.direction, c.outcome_key, c.duration_seconds, c.phone_number, c.recording_url, c.recording_file_id, c.provider, " +
	"c.provider_call_id, c.session_id, o.name, COALESCE(o.is_connected, FALSE), c.transcript, c.transcript_status, c.transcribed_at, c.updated_at " +
	"FROM activity_calls c LEFT JOIN call_outcomes o ON o.`key` = c.outcome_key WHERE c.activity_id IN "

func scanCall(row database.Row) (found call, err error) {
	return found, row.Scan(&found.id, &found.Direction, &found.OutcomeKey, &found.Duration, &found.Phone, &found.RecordingURL, &found.FileID, &found.Provider,
		&found.CallID, &found.SessionID, &found.outcomeName, &found.connected, &found.transcript, &found.transcriptStatus, &found.transcribedAt, &found.updatedAt)
}

func findCalls(ctx context.Context, ids []string) ([]call, error) {
	db, err := tenant.DB(ctx)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return database.All(ctx, db, scanCall, selectCalls+"("+database.Marks(len(ids))+")", database.Arguments(ids)...)
}

func findCall(ctx context.Context, id string) (*call, error) {
	found, err := findCalls(ctx, []string{id})
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func callOfProvider(ctx context.Context, provider, callID string) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := database.First(ctx, db, database.Value[string], "SELECT activity_id FROM activity_calls WHERE provider = ? AND provider_call_id = ?", provider, callID)
	if err != nil || found == nil {
		return "", err
	}
	return *found, nil
}

func insertCall(ctx context.Context, tx *database.Tx, id string, made *details, at time.Time) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO activity_calls (activity_id, direction, outcome_key, duration_seconds, phone_number, recording_url, recording_file_id, "+
		"provider, provider_call_id, session_id, created_at, updated_at) VALUES ("+database.Marks(12)+")",
		id, made.Direction, made.OutcomeKey, made.Duration, made.Phone, made.RecordingURL, made.FileID, made.Provider, made.CallID, made.SessionID, at, at)
	return err
}

func updateCall(ctx context.Context, tx *database.Tx, id string, made *details, at time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE activity_calls SET direction = ?, outcome_key = ?, duration_seconds = ?, phone_number = ?, recording_url = ?, "+
		"recording_file_id = ?, updated_at = ? WHERE activity_id = ?",
		made.Direction, made.OutcomeKey, made.Duration, made.Phone, made.RecordingURL, made.FileID, at, id)
	return err
}

func markTranscript(ctx context.Context, q database.Querier, id, status string) error {
	_, err := database.Exec(ctx, q, "UPDATE activity_calls SET transcript_status = ? WHERE activity_id = ?", status, id)
	return err
}

func saveTranscript(ctx context.Context, q database.Querier, id string, heard *transcript) error {
	_, err := database.Exec(ctx, q, "UPDATE activity_calls SET transcript = ?, transcript_status = ?, transcribed_at = ?, "+
		"recording_file_id = CASE WHEN ? THEN recording_file_id ELSE NULL END WHERE activity_id = ?", heard.text, heard.status, heard.at, heard.keep, id)
	return err
}

type reportedCall struct {
	id, outcome string
	seconds     uint64
}

func reportedCalls(ctx context.Context, ids []string) ([]reportedCall, error) {
	db, err := tenant.DB(ctx)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found reportedCall, err error) {
		return found, row.Scan(&found.id, &found.outcome, &found.seconds)
	}, "SELECT activity_id, outcome_key, COALESCE(duration_seconds, 0) FROM activity_calls WHERE activity_id IN ("+database.Marks(len(ids))+")", database.Arguments(ids)...)
}

func viewRemoved(ctx context.Context, tx *database.Tx, _, id string) error {
	_, err := database.Exec(ctx, tx, "UPDATE call_sessions SET view_id = NULL WHERE view_id = ?", id)
	return err
}

func taskPurged(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
	for _, statement := range []string{"DELETE FROM activity_calls WHERE activity_id = ?", "UPDATE call_session_items SET activity_id = NULL WHERE activity_id = ?"} {
		if _, err := database.Exec(ctx, tx, statement, subject.ID); err != nil {
			return err
		}
	}
	return nil
}
