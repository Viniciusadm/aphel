package sequences

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/httpapi"
	"aphel/record"
	"aphel/table"
	"aphel/tenant"
)

const (
	templateReference = "email.template"
	mailboxReference  = "email.mailbox"
	positionShift     = 100_000
)

var (
	sequenceTable = table.New[sequence]("sequences")
	stepTable     = table.New[step]("sequence_steps")
	unmarked      = strings.NewReplacer("%", "", "_", "")
)

func ids(found []sequence) []string {
	keys := make([]string, len(found))
	for index := range found {
		keys[index] = found[index].ID
	}
	return keys
}

func withSteps(ctx context.Context, q database.Querier, found []sequence) error {
	if len(found) == 0 {
		return nil
	}
	steps, err := stepTable.Where(ctx, q, database.NewStatement("WHERE sequence_id IN ").AddList(ids(found)).Add(" ORDER BY sequence_id, position"))
	if err != nil {
		return err
	}
	owned := map[string][]step{}
	for index := range steps {
		owned[steps[index].SequenceID] = append(owned[steps[index].SequenceID], steps[index])
	}
	for index := range found {
		found[index].Steps = append([]step{}, owned[found[index].ID]...)
	}
	return nil
}

func findSequence(ctx context.Context, id string) (*sequence, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := sequenceTable.Select(ctx, db, "WHERE id = ?", id)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], withSteps(ctx, db, found)
}

func findSequences(ctx context.Context, wanted *listQuery, offset, limit int) (total int, found []sequence, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, nil, err
	}
	condition := database.NewStatement("WHERE TRUE")
	if wanted.Active != nil {
		condition.Add(" AND is_active = ?", *wanted.Active)
	}
	if search := unmarked.Replace(httpapi.Trimmed(wanted.Search)); search != "" {
		condition.Add(" AND name LIKE ?", "%"+search+"%")
	}
	counted, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM sequences ").Append(condition))
	if err != nil || counted == nil {
		return 0, nil, err
	}
	found, err = sequenceTable.Where(ctx, db, condition.Add(" ORDER BY name, id LIMIT ? OFFSET ?", limit, offset))
	if err != nil {
		return 0, nil, err
	}
	return *counted, found, withSteps(ctx, db, found)
}

func everySequence(ctx context.Context) ([]sequence, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := sequenceTable.Select(ctx, db, "ORDER BY `key`")
	if err != nil {
		return nil, err
	}
	return found, withSteps(ctx, db, found)
}

func takenKeys(ctx context.Context, base, except string) (map[string]bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := database.All(ctx, db, database.Value[string], "SELECT `key` FROM sequences WHERE (`key` = ? OR LEFT(`key`, CHAR_LENGTH(?) + 1) = CONCAT(?, '_')) AND id <> ?",
		base, base, base, except)
	taken := make(map[string]bool, len(stored))
	for _, one := range stored {
		taken[one] = true
	}
	return taken, err
}

func insertSequence(ctx context.Context, tx *database.Tx, created *sequence) error {
	if err := sequenceTable.Insert(ctx, tx, created); err != nil {
		return err
	}
	return saveSteps(ctx, tx, created)
}

func updateSequence(ctx context.Context, tx *database.Tx, updated *sequence) error {
	if err := sequenceTable.Update(ctx, tx, updated); err != nil {
		return err
	}
	gone := database.NewStatement("DELETE FROM sequence_steps WHERE sequence_id = ?", updated.ID)
	if len(updated.Steps) > 0 {
		kept := make([]string, len(updated.Steps))
		for index := range updated.Steps {
			kept[index] = updated.Steps[index].ID
		}
		gone.Add(" AND id NOT IN ").AddList(kept)
	}
	if _, err := database.Run(ctx, tx, gone); err != nil || len(updated.Steps) == 0 {
		return err
	}
	if _, err := database.Exec(ctx, tx, "UPDATE sequence_steps SET position = position + ? WHERE sequence_id = ?", positionShift, updated.ID); err != nil {
		return err
	}
	return saveSteps(ctx, tx, updated)
}

func saveSteps(ctx context.Context, tx *database.Tx, saved *sequence) error {
	if len(saved.Steps) == 0 {
		return nil
	}
	statement := database.NewStatement("INSERT INTO sequence_steps (id, sequence_id, position, kind, wait_days, template_id, subject, body_html, title, created_at, updated_at) VALUES ")
	for index := range saved.Steps {
		if index > 0 {
			statement.Add(", ")
		}
		one := &saved.Steps[index]
		statement.Add("("+database.Marks(11)+")", one.ID, saved.ID, one.Position, one.Kind, one.WaitDays, one.TemplateID, one.Subject, one.HTML, one.Title, saved.UpdatedAt, saved.UpdatedAt)
	}
	_, err := database.Run(ctx, tx, statement.Add(" ON DUPLICATE KEY UPDATE position = VALUES(position), kind = VALUES(kind), wait_days = VALUES(wait_days), "+
		"template_id = VALUES(template_id), subject = VALUES(subject), body_html = VALUES(body_html), title = VALUES(title), updated_at = VALUES(updated_at)"))
	return err
}

func visibleTo(statement *database.Statement, visible *access.Visibility) *database.Statement {
	if visible.Reach == access.Organization {
		return statement
	}
	statement.Add(" AND (e.enrolled_by = ?", visible.UserID)
	if len(visible.TeamIDs) > 0 {
		statement.Add(" OR e.enrolled_by IN (SELECT tm.user_id FROM team_memberships tm WHERE tm.team_id IN ").AddList(visible.TeamIDs).Add(")")
	}
	return statement.Add(")")
}

func countEnrollments(ctx context.Context, found []sequence, visible *access.Visibility) error {
	if len(found) == 0 {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	places := make(map[string]int, len(found))
	for index := range found {
		places[found[index].ID], found[index].Enrollments = index, counts{}
	}
	statement := visibleTo(database.NewStatement("SELECT e.sequence_id, e.status, COUNT(*) FROM sequence_enrollments e WHERE e.sequence_id IN ").AddList(ids(found)), visible)
	_, err = database.Select(ctx, db, func(row database.Row) (none struct{}, err error) {
		var id string
		var state status
		var total uint64
		if err := row.Scan(&id, &state, &total); err != nil {
			return none, err
		}
		found[places[id]].Enrollments.add(state, total)
		return none, nil
	}, statement.Add(" GROUP BY e.sequence_id, e.status"))
	return err
}

func (c *counts) add(state status, total uint64) {
	switch state {
	case active:
		c.Active = total
	case paused:
		c.Paused = total
	case finished:
		c.Completed = total
	case left:
		c.Exited = total
	}
}

func measuredSteps(ctx context.Context, sequenceID string, visible *access.Visibility) (map[uint32]stepMetrics, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	measured := map[uint32]stepMetrics{}
	runs := database.NewStatement("SELECT r.position, COUNT(*), COUNT(IF(r.status IN ('sent', 'created'), 1, NULL)), COUNT(r.opened_at), COUNT(r.replied_at), COUNT(r.bounced_at), "+
		"COUNT(IF(r.status = 'failed', 1, NULL)) FROM sequence_step_runs r JOIN sequence_enrollments e ON e.id = r.enrollment_id WHERE r.sequence_id = ?", sequenceID)
	_, err = database.Select(ctx, db, func(row database.Row) (none struct{}, err error) {
		var one stepMetrics
		err = row.Scan(&one.Position, &one.Executed, &one.Sent, &one.Opened, &one.Replied, &one.Bounced, &one.Failed)
		measured[one.Position] = one
		return none, err
	}, visibleTo(runs, visible).Add(" GROUP BY r.position"))
	if err != nil {
		return nil, err
	}
	exits := database.NewStatement("SELECT e.exit_position, COUNT(*) FROM sequence_enrollments e WHERE e.sequence_id = ? AND e.status = 'exited' AND e.exit_position IS NOT NULL", sequenceID)
	_, err = database.Select(ctx, db, func(row database.Row) (none struct{}, err error) {
		var position uint32
		var total uint64
		err = row.Scan(&position, &total)
		one := measured[position]
		one.Exits = total
		measured[position] = one
		return none, err
	}, visibleTo(exits, visible).Add(" GROUP BY e.exit_position"))
	return measured, err
}

func sequenceKeys(ctx context.Context) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Pairs(ctx, db, "SELECT id, `key` FROM sequences")
}

func packageKeys(whole *configuration.Package) []string {
	written, _ := whole.Section(sectionKey).([]any)
	var keys []string
	for _, entry := range written {
		content, _ := entry.(map[string]any)
		if one, named := content["key"].(string); named {
			keys = append(keys, one)
		}
	}
	return keys
}

func referenceRemoved(ctx context.Context, tx *database.Tx, kind, id string) error {
	statement := "UPDATE sequence_steps SET template_id = NULL WHERE template_id = ?"
	if kind == mailboxReference {
		statement = "UPDATE sequence_enrollments SET mailbox_id = NULL WHERE mailbox_id = ?"
	}
	_, err := database.Exec(ctx, tx, statement, id)
	return err
}

func contactPurged(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM sequence_enrollments WHERE contact_id = ?", subject.ID)
	return err
}
