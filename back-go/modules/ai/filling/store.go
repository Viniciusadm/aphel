package filling

import (
	"context"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

const decisionsRead = 200

var (
	keptRules     = table.New[storedRule]("ai_field_rules")
	keptRuns      = table.New[run]("ai_field_runs")
	keptDecisions = table.New[decision]("ai_field_decisions")
	keptExamples  = table.New[Example]("ai_field_examples")
)

func storedRules(ctx context.Context, kind string) ([]storedRule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		return keptRules.Select(ctx, db, "ORDER BY record_type, field_key")
	}
	return keptRules.Select(ctx, db, "WHERE record_type = ? ORDER BY record_type, field_key", kind)
}

func keepRule(ctx context.Context, tx *database.Tx, rule *storedRule) error {
	_, err := database.Exec(ctx, tx, `INSERT INTO ai_field_rules (id, record_type, field_key, kind, instructions, threshold, enabled) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE kind = VALUES(kind), instructions = VALUES(instructions), threshold = VALUES(threshold), enabled = VALUES(enabled)`,
		rule.ID, rule.Type, rule.Field, rule.Kind, rule.Instructions, rule.Threshold, rule.Enabled)
	return err
}

func removeRule(ctx context.Context, tx *database.Tx, kind, key string) (bool, error) {
	removed, err := database.Exec(ctx, tx, "DELETE FROM ai_field_rules WHERE record_type = ? AND field_key = ?", kind, key)
	return removed > 0, err
}

func keepRun(ctx context.Context, made *run) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return keptRuns.Insert(ctx, db, made)
}

func textsRead(ctx context.Context, q database.Querier, runs []string) (map[string]string, error) {
	found := make(map[string]string, len(runs))
	if len(runs) == 0 {
		return found, nil
	}
	rows, err := database.All(ctx, q, func(row database.Row) (pair [2]string, err error) {
		return pair, row.Scan(&pair[0], &pair[1])
	}, "SELECT id, input_text FROM ai_field_runs WHERE id IN ("+database.Marks(len(runs))+")", database.Arguments(runs)...)
	for _, pair := range rows {
		found[pair[0]] = pair[1]
	}
	return found, err
}

func supersede(ctx context.Context, tx *database.Tx, subject change.Ref, keys []string) error {
	_, err := database.Exec(ctx, tx, `UPDATE ai_field_decisions SET status = 'superseded' WHERE record_type = ? AND record_id = ? AND status IN ('applied', 'suggested')
		AND field_key IN (`+database.Marks(len(keys))+")", append([]any{subject.Type, subject.ID}, database.Arguments(keys)...)...)
	return err
}

func openDecisions(ctx context.Context, tx *database.Tx, subject change.Ref, keys []string) ([]decision, error) {
	return keptDecisions.Select(ctx, tx, "WHERE record_type = ? AND record_id = ? AND status IN ('applied', 'suggested') AND field_key IN ("+database.Marks(len(keys))+
		") ORDER BY created_at DESC FOR UPDATE", append([]any{subject.Type, subject.ID}, database.Arguments(keys)...)...)
}

func resolve(ctx context.Context, tx *database.Tx, id, from, status, by string, at time.Time) (bool, error) {
	resolved, err := database.Exec(ctx, tx, "UPDATE ai_field_decisions SET status = ?, resolved_by = ?, resolved_at = ? WHERE id = ? AND status = ?", status, by, at, id, from)
	return resolved > 0, err
}

func findDecision(ctx context.Context, id string) (*decision, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return keptDecisions.Find(ctx, db, id)
}

func decisionsOf(ctx context.Context, subject change.Ref) ([]decision, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return keptDecisions.Select(ctx, db, "WHERE record_type = ? AND record_id = ? ORDER BY created_at DESC LIMIT ?", subject.Type, subject.ID, decisionsRead)
}

func suggestedDecisions(ctx context.Context, q database.Querier, kind string, offset, limit int) ([]decision, error) {
	if kind == "" {
		return keptDecisions.Select(ctx, q, "WHERE status = 'suggested' ORDER BY created_at DESC LIMIT ? OFFSET ?", limit, offset)
	}
	return keptDecisions.Select(ctx, q, "WHERE status = 'suggested' AND record_type = ? ORDER BY created_at DESC LIMIT ? OFFSET ?", kind, limit, offset)
}

func forget(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM ai_field_runs WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return err
}

const exampleRecord = ", (SELECT d.record_id FROM ai_field_decisions d WHERE d.id = ai_field_examples.decision_id) FROM ai_field_examples "

func selectExamples(ctx context.Context, q database.Querier, rest string, arguments ...any) ([]Example, error) {
	return database.All(ctx, q, func(row database.Row) (found Example, err error) {
		return found, row.Scan(append(keptExamples.Targets(&found), &found.RecordID)...)
	}, "SELECT "+keptExamples.Columns()+exampleRecord+rest, arguments...)
}

func findExample(ctx context.Context, id string) (*Example, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := selectExamples(ctx, db, "WHERE id = ?", id)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func saveExample(ctx context.Context, tx *database.Tx, example *Example) (bool, error) {
	var correct *string
	if example.Correct != nil {
		encoded, err := database.JSON(example.Correct)
		if err != nil {
			return false, err
		}
		correct = &encoded
	}
	saved, err := database.Exec(ctx, tx, `UPDATE ai_field_examples SET correct_value = ?, correct_label = ?, note = ?, status = ?, reviewed_by = ?, reviewed_at = ?, version = version + 1
		WHERE id = ? AND version = ?`, correct, example.CorrectLabel, example.Note, example.Status, example.ReviewedBy, example.ReviewedAt, example.ID, example.Version)
	return saved > 0, err
}

func Examples(ctx context.Context, status string, offset, limit int) (found []Example, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	counted, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM ai_field_examples WHERE status = ?", status)
	if err != nil {
		return nil, 0, err
	}
	found, err = selectExamples(ctx, db, "WHERE status = ? ORDER BY updated_at DESC LIMIT ? OFFSET ?", status, limit, offset)
	return found, *counted, err
}

func approvedExamples(ctx context.Context, kind string, keys []string, each int) ([]Example, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return selectExamples(ctx, db, `JOIN (SELECT id AS ranked, ROW_NUMBER() OVER (PARTITION BY field_key ORDER BY updated_at DESC) AS place FROM ai_field_examples
		WHERE record_type = ? AND status = 'approved' AND field_key IN (`+database.Marks(len(keys))+`)) places ON places.ranked = ai_field_examples.id AND places.place <= ?
		ORDER BY updated_at DESC`, append(append([]any{kind}, database.Arguments(keys)...), each)...)
}
