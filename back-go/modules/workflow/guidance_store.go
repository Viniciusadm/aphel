package workflow

import (
	"context"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/table"
)

type guidanceText struct {
	StageID   string       `db:"stage_id,key"`
	Guidance  string       `db:"guidance"`
	UpdatedBy *string      `db:"updated_by"`
	CreatedAt clock.Moment `db:"created_at"`
	UpdatedAt clock.Moment `db:"updated_at"`
}

type checklistItem struct {
	ID        string       `db:"id,key"`
	StageID   string       `db:"stage_id,fixed"`
	Key       string       `db:"key"`
	Label     string       `db:"label"`
	Required  bool         `db:"is_required"`
	Position  int          `db:"position"`
	CreatedAt clock.Moment `db:"created_at"`
	UpdatedAt clock.Moment `db:"updated_at"`
}

type progress struct {
	item   string
	by     *string
	byName *string
	at     clock.Moment
}

var (
	guidanceTexts = table.New[guidanceText]("workflow_stage_guidance")
	checklists    = table.New[checklistItem]("workflow_stage_checklist_items")
)

const inChecklistOrder = "position, created_at, id"

func guidanceOf(ctx context.Context, stageID string) (*guidanceText, error) {
	return first(ctx, guidanceTexts, "WHERE stage_id = ?", stageID)
}

func allGuidance(ctx context.Context) ([]guidanceText, error) {
	return selected(ctx, guidanceTexts, "ORDER BY stage_id")
}

func itemsOf(ctx context.Context, stageID string) ([]checklistItem, error) {
	return selected(ctx, checklists, "WHERE stage_id = ? ORDER BY "+inChecklistOrder, stageID)
}

func allItems(ctx context.Context) ([]checklistItem, error) {
	return selected(ctx, checklists, "ORDER BY stage_id, "+inChecklistOrder)
}

func itemByID(ctx context.Context, id string) (*checklistItem, error) {
	return first(ctx, checklists, "WHERE id = ?", id)
}

func saveGuidance(ctx context.Context, tx *database.Tx, text *guidanceText) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO workflow_stage_guidance (stage_id, guidance, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE guidance = VALUES(guidance), updated_by = VALUES(updated_by), updated_at = VALUES(updated_at)",
		text.StageID, text.Guidance, text.UpdatedBy, text.CreatedAt.Time, text.UpdatedAt.Time)
	return err
}

func progressOf(ctx context.Context, subject change.Ref) (map[string]progress, error) {
	db, err := querier(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, func(row database.Row) (found progress, err error) {
		return found, row.Scan(&found.item, &found.by, &found.byName, &found.at)
	}, "SELECT p.item_id, p.done_by, u.display_name, p.done_at FROM workflow_checklist_progress p LEFT JOIN users u ON u.id = p.done_by "+
		"WHERE p.record_type = ? AND p.record_id = ?", subject.Type, subject.ID)
	done := make(map[string]progress, len(found))
	for _, entry := range found {
		done[entry.item] = entry
	}
	return done, err
}

func markDone(ctx context.Context, tx *database.Tx, subject change.Ref, itemID, userID string) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO workflow_checklist_progress (record_type, record_id, item_id, done_by, done_at) VALUES (?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE done_by = VALUES(done_by), done_at = VALUES(done_at)", subject.Type, subject.ID, itemID, userID, clock.Now())
	return err
}

func markPending(ctx context.Context, tx *database.Tx, subject change.Ref, itemID string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM workflow_checklist_progress WHERE record_type = ? AND record_id = ? AND item_id = ?", subject.Type, subject.ID, itemID)
	return err
}

func forgetProgress(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM workflow_checklist_progress WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return err
}
