package leads

import (
	"context"
	"encoding/json"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/people"
	"aphel/database"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/table"
	"aphel/tenant"
)

var reasons = table.New[Reason]("lead_disqualification_reasons")

func readSettings(ctx context.Context) (*Settings, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, func(row database.Row) (*Settings, error) {
		var (
			written      []byte
			stored       []storedRule
			disqualified *string
			updated      clock.Moment
		)
		if err := row.Scan(&written, &disqualified, &updated); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(written, &stored); err != nil {
			return nil, err
		}
		settings := settingsFrom(stored)
		settings.Disqualified, settings.UpdatedAt = disqualified, &updated
		return settings, nil
	}, "SELECT rules, disqualified_stage, updated_at FROM lifecycle_settings WHERE id = 1")
	if err != nil {
		return nil, err
	}
	if found == nil {
		return settingsFrom(nil), nil
	}
	return *found, nil
}

func writeSettings(ctx context.Context, tx *database.Tx, settings *Settings, author string, at time.Time) error {
	rules, err := database.JSON(settings.Rules)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO lifecycle_settings (id, rules, disqualified_stage, updated_by, created_at, updated_at) VALUES (1, ?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE rules = VALUES(rules), disqualified_stage = VALUES(disqualified_stage), updated_by = VALUES(updated_by), updated_at = VALUES(updated_at)",
		rules, settings.Disqualified, author, at, at)
	return err
}

func listedReasons(ctx context.Context, inactive bool) ([]Reason, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	const inOrder = "ORDER BY position, created_at"
	if inactive {
		return reasons.Select(ctx, db, inOrder)
	}
	return reasons.Select(ctx, db, "WHERE is_active = TRUE "+inOrder)
}

func reasonByID(ctx context.Context, id string) (*Reason, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return reasons.Find(ctx, db, id)
}

func placeReasons(ctx context.Context, tx *database.Tx, ids []string, at time.Time) error {
	positions := database.NewStatement("UPDATE lead_disqualification_reasons SET position = CASE id")
	for position, id := range ids {
		positions.Add(" WHEN ? THEN ?", id, position)
	}
	_, err := database.Run(ctx, tx, positions.Add(" ELSE position END, updated_at = ? WHERE id IN ", at).AddList(ids))
	return err
}

type disqualification struct {
	contact string
	reason  *Reason
	note    *string
	from    *string
	at      time.Time
}

func (d *disqualification) insert(ctx context.Context, tx *database.Tx, author change.Actor) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO lead_disqualifications (id, contact_id, reason_id, reason_name, note, from_stage, actor_type, actor_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		clock.NewID(), d.contact, d.reason.ID, d.reason.Name, d.note, d.from, author.Kind, author.ID, d.at)
	return err
}

type move struct {
	subject  change.Ref
	from, to *string
	author   change.Actor
}

func (m *move) record(ctx context.Context, tx *database.Tx, at time.Time) error {
	if _, err := database.Exec(ctx, tx, "UPDATE lifecycle_stage_history SET left_at = ? WHERE record_type = ? AND record_id = ? AND left_at IS NULL", at, m.subject.Type, m.subject.ID); err != nil || m.to == nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO lifecycle_stage_history (id, record_type, record_id, from_stage, to_stage, entered_at, actor_type, actor_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		clock.NewID(), m.subject.Type, m.subject.ID, m.from, *m.to, at, m.author.Kind, m.author.ID)
	return err
}

func historyRows(ctx context.Context, kind, id string) ([]Passage, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found Passage, err error) {
		return found, row.Scan(&found.ID, &found.From, &found.To, &found.EnteredAt, &found.LeftAt, &found.Actor.Type, &found.Actor.ID, &found.Actor.Name)
	}, "SELECT h.id, h.from_stage, h.to_stage, h.entered_at, h.left_at, h.actor_type, h.actor_id, u.display_name FROM lifecycle_stage_history h "+
		"LEFT JOIN users u ON h.actor_type = 'user' AND u.id = h.actor_id WHERE h.record_type = ? AND h.record_id = ? ORDER BY h.entered_at DESC, h.id DESC LIMIT 200", kind, id)
}

func stageIn(ctx context.Context, tx *database.Tx, entity *record.Entity, id string) (stage *string, found bool, err error) {
	version, err := records.LockVersion(ctx, tx, entity, id)
	if err != nil || version == nil {
		return nil, false, err
	}
	stored, err := database.First(ctx, tx, database.Value[*string], "SELECT lifecycle_stage FROM "+database.Quote(sideTables[entity.Type])+" WHERE record_id = ?", id)
	if err != nil || stored == nil {
		return nil, true, err
	}
	return *stored, true, nil
}

func currentStage(ctx context.Context, entity *record.Entity, id string) (stage *string, found bool, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, false, err
	}
	stored, err := database.First(ctx, db, database.Value[*string], "SELECT e.lifecycle_stage FROM "+database.Quote(entity.Table)+" r LEFT JOIN "+database.Quote(sideTables[entity.Type])+
		" e ON e.record_id = r.id WHERE r.id = ? AND r.deleted_at IS NULL", id)
	if err != nil || stored == nil {
		return nil, false, err
	}
	return *stored, true, nil
}

func forget(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
	if subject.Type == people.Record {
		if _, err := database.Exec(ctx, tx, "DELETE FROM lead_disqualifications WHERE contact_id = ?", subject.ID); err != nil {
			return err
		}
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM lifecycle_stage_history WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return err
}

type visibleRecords struct {
	entity *record.Entity
}

func (v visibleRecords) among(ctx context.Context, s *database.Statement, archived query.Archived) (*database.Statement, error) {
	plan, err := query.Prepare(ctx, v.entity, &query.Query{Archived: archived, Limit: 1})
	if err == nil {
		err = plan.Constrain(ctx)
	}
	if err != nil {
		return nil, err
	}
	return s.Append(plan.IDs()).Add(")"), nil
}

func (v visibleRecords) spans(ctx context.Context, since time.Time) ([]span, error) {
	s, err := v.among(ctx, database.NewStatement("SELECT h.record_id, h.to_stage, h.entered_at, h.left_at FROM lifecycle_stage_history h WHERE h.record_type = ? AND h.entered_at >= ? AND h.record_id IN (",
		v.entity.Type, since), query.WithArchived)
	if err != nil {
		return nil, err
	}
	return selected(ctx, s.Add(" ORDER BY h.record_id, h.entered_at"), func(row database.Row) (found span, err error) {
		return found, row.Scan(&found.record, &found.stage, &found.entered, &found.left)
	})
}

func (v visibleRecords) current(ctx context.Context) ([]stageCount, error) {
	s, err := v.among(ctx, database.NewStatement("SELECT e.lifecycle_stage, COUNT(*) FROM "+database.Quote(sideTables[v.entity.Type])+" e WHERE e.lifecycle_stage IS NOT NULL AND e.record_id IN ("), query.WithoutArchived)
	if err != nil {
		return nil, err
	}
	return selected(ctx, s.Add(" GROUP BY e.lifecycle_stage"), func(row database.Row) (found stageCount, err error) {
		return found, row.Scan(&found.stage, &found.count)
	})
}

func (v visibleRecords) disqualified(ctx context.Context, period *window) ([]reasonCount, error) {
	s, err := v.among(ctx, database.NewStatement("SELECT q.reason_id, q.reason_name, COUNT(*) AS total FROM lead_disqualifications q WHERE q.created_at >= ? AND q.created_at < ? AND q.contact_id IN (",
		period.start(), period.end()), query.WithArchived)
	if err != nil {
		return nil, err
	}
	return selected(ctx, s.Add(" GROUP BY q.reason_id, q.reason_name ORDER BY total DESC, q.reason_name"), func(row database.Row) (found reasonCount, err error) {
		return found, row.Scan(&found.ID, &found.Name, &found.Count)
	})
}

func selected[T any](ctx context.Context, s *database.Statement, scan func(database.Row) (T, error)) ([]T, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, scan, s)
}
