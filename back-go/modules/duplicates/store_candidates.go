package duplicates

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/tenant"
)

func subtitleSQL(alias string, columns []string) string {
	if len(columns) == 0 {
		return noText
	}
	written := make([]string, len(columns))
	for index, column := range columns {
		written[index] = "CAST(" + database.Column(alias, column) + " AS CHAR)"
	}
	return "COALESCE(" + strings.Join(written, ", ") + ")"
}

func (k *kind) candidates(subtitles []string) *database.Statement {
	side := func(alias string) string {
		owner := noText
		if k.OwnerColumn != "" {
			owner = database.Column(alias, k.OwnerColumn)
		}
		return alias + ".id, " + database.Column(alias, k.titleColumn()) + ", " + subtitleSQL(alias, subtitles) + ", " + owner + ", " + alias + ".created_at"
	}
	table := database.Quote(k.Table)
	return database.NewStatement("SELECT c.id, c.record_type, c.rules, c.status, c.detected_at, c.resolved_at, " + side("a") + ", " + side("b") +
		" FROM duplicate_candidates c JOIN " + table + " a ON a.id = c.record_id JOIN " + table + " b ON b.id = c.duplicate_id WHERE TRUE")
}

func scanCandidate(row database.Row) (found candidate, err error) {
	var rules []byte
	var titles [2]*string
	first, second := &found.Record, &found.Duplicate
	if err := row.Scan(&found.ID, &found.RecordType, &rules, &found.Status, &found.DetectedAt, &found.ResolvedAt,
		&first.ID, &titles[0], &first.Subtitle, &first.OwnerID, &first.CreatedAt,
		&second.ID, &titles[1], &second.Subtitle, &second.OwnerID, &second.CreatedAt); err != nil {
		return found, err
	}
	for index, side := range []*summary{first, second} {
		if titles[index] != nil {
			side.Title = *titles[index]
		}
	}
	found.Rules = []rule{}
	return found, json.Unmarshal(rules, &found.Rules)
}

func (k *kind) list(ctx context.Context, wanted status, scope *access.Scope, visible access.Visibility, subtitles []string, page httpapi.Page) ([]candidate, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	filtered := func(s *database.Statement) *database.Statement {
		s.Add(" AND c.record_type = ? AND c.status = ?", k.Type, wanted)
		for _, column := range []string{"c.record_id", "c.duplicate_id"} {
			s.Add(" AND " + column + " IN (SELECT r.id FROM " + database.Quote(k.Table) + " r WHERE TRUE")
			if wanted != merged {
				s.Add(" AND " + database.Column("r", k.DeletedColumn) + " IS NULL")
			}
			k.Restrict(s, scope, visible, "r")
			s.Add(")")
		}
		return s
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], filtered(database.NewStatement("SELECT COUNT(*) FROM duplicate_candidates c WHERE TRUE")))
	if err != nil || *total == 0 {
		return nil, 0, err
	}
	found, err := database.Select(ctx, db, scanCandidate, filtered(k.candidates(subtitles)).Add(" ORDER BY c.detected_at DESC, c.id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

func candidateType(ctx context.Context, id string) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := database.First(ctx, db, database.Value[string], "SELECT record_type FROM duplicate_candidates WHERE id = ?", id)
	if err != nil || found == nil {
		return "", err
	}
	return *found, nil
}

func (k *kind) candidate(ctx context.Context, id string, subtitles []string) (*candidate, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.SelectFirst(ctx, db, scanCandidate, k.candidates(subtitles).Add(" AND c.id = ?", id))
}

func markDismissed(ctx context.Context, tx *database.Tx, id, user string, at time.Time) (bool, error) {
	count, err := database.Exec(ctx, tx, "UPDATE duplicate_candidates SET status = ?, resolved_by = ?, resolved_at = ? WHERE id = ? AND status = 'pending'", dismissed, user, at, id)
	return count > 0, err
}

type waiting struct {
	id string
	match
}

func (k *kind) waiting(ctx context.Context, after string) ([]waiting, error) {
	s := database.NewStatement("SELECT id, record_id, duplicate_id, rules FROM duplicate_candidates WHERE status = 'pending' AND record_type = ?", k.Type)
	if after != "" {
		s.Add(" AND id > ?", after)
	}
	return selectOn(ctx, func(row database.Row) (found waiting, err error) {
		var rules []byte
		if err := row.Scan(&found.id, &found.record, &found.duplicate, &rules); err != nil {
			return found, err
		}
		return found, json.Unmarshal(rules, &found.rules)
	}, s.Add(" ORDER BY id LIMIT ?", cleanupBatch))
}

func settle(ctx context.Context, stale []string, changed []waiting) error {
	if len(stale)+len(changed) == 0 {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if len(stale) > 0 {
			if _, err := database.Run(ctx, tx, database.NewStatement("DELETE FROM duplicate_candidates WHERE status = 'pending' AND id IN ").AddList(stale)); err != nil {
				return err
			}
		}
		for _, one := range changed {
			rules, err := payload.Encode(one.rules)
			if err != nil {
				return err
			}
			if _, err := database.Exec(ctx, tx, "UPDATE duplicate_candidates SET rules = ? WHERE id = ? AND status = 'pending'", string(rules), one.id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (k *kind) versions(ctx context.Context, q database.Querier, ids []string, lock string) (map[string]*clock.Moment, error) {
	version := "CAST(NULL AS DATETIME)"
	if known := k.Field("updated_at"); known != nil {
		version = database.Column("r", known.StoredIn())
	}
	found := map[string]*clock.Moment{}
	s := k.from(database.NewStatement("SELECT r.id, " + version)).Add(" AND r.id IN ").AddList(ids)
	_, err := database.Select(ctx, q, func(row database.Row) (id string, err error) {
		var at *clock.Moment
		err = row.Scan(&id, &at)
		found[id] = at
		return id, err
	}, s.Add(lock))
	return found, err
}

func moveCore(ctx context.Context, tx *database.Tx, kind, from, to string) (map[string]int64, error) {
	attachments, err := database.Exec(ctx, tx, "UPDATE IGNORE attachments SET record_id = ? WHERE record_type = ? AND record_id = ?", to, kind, from)
	if err != nil {
		return nil, err
	}
	if _, err := database.Exec(ctx, tx, "DELETE FROM attachments WHERE record_type = ? AND record_id = ?", kind, from); err != nil {
		return nil, err
	}
	references, err := database.Exec(ctx, tx, "UPDATE custom_field_values v JOIN field_definitions f ON f.id = v.field_id SET v.value_text = ? "+
		"WHERE f.field_type = 'record' AND JSON_UNQUOTE(JSON_EXTRACT(f.config, '$.target_record_type')) = ? AND v.value_text = ?", to, kind, from)
	if err != nil {
		return nil, err
	}
	moved := map[string]int64{"attachments": attachments, "references": references, "relationships": 0}
	for _, side := range [][2]string{{"from_id", "from_type"}, {"to_id", "to_type"}} {
		links := "record_relations l JOIN relationship_definitions d ON d.id = l.relationship_id"
		count, err := database.Exec(ctx, tx, "UPDATE IGNORE "+links+" SET l."+side[0]+" = ? WHERE d."+side[1]+" = ? AND l."+side[0]+" = ?", to, kind, from)
		if err != nil {
			return nil, err
		}
		moved["relationships"] += count
		if _, err := database.Exec(ctx, tx, "DELETE l FROM "+links+" WHERE d."+side[1]+" = ? AND l."+side[0]+" = ?", kind, from); err != nil {
			return nil, err
		}
	}
	return moved, nil
}

func (m *merging) copyColumns(ctx context.Context, tx *database.Tx, columns []string) error {
	if len(columns) == 0 {
		return nil
	}
	table := database.Quote(m.Table)
	s := database.NewStatement("UPDATE "+table+" p JOIN "+table+" d ON d.id = ? SET ", m.duplicate)
	for index, column := range columns {
		if index > 0 {
			s.Add(", ")
		}
		s.Add(database.Column("p", column) + " = " + database.Column("d", column))
	}
	if known := m.Field("updated_at"); known != nil {
		s.Add(", "+database.Column("p", known.StoredIn())+" = ?", m.at)
	}
	s.Add(" WHERE p.id = ? AND "+database.Column("p", m.DeletedColumn)+" IS NULL AND "+database.Column("d", m.DeletedColumn)+" IS NULL", m.primary)
	m.Parted(s, "p")
	m.Parted(s, "d")
	_, err := database.Run(ctx, tx, s)
	return err
}
