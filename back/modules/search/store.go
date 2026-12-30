package search

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/record"
	"aphel/tenant"
)

const indexTable = "search_index"

type sourceRow struct {
	id      string
	owner   *string
	removed bool
	values  map[string]string
}

func (t *typeIndex) source() *database.Statement {
	owner, removed := "NULL", "FALSE"
	if t.entity.OwnerColumn != "" {
		owner = database.Column("r", t.entity.OwnerColumn)
	}
	var gone []string
	for _, column := range []string{t.entity.DeletedColumn, t.entity.ArchivedColumn} {
		if column != "" {
			gone = append(gone, database.Column("r", column)+" IS NOT NULL")
		}
	}
	if len(gone) > 0 {
		removed = strings.Join(gone, " OR ")
	}
	s := database.NewStatement("SELECT r.id, " + owner + ", " + removed)
	for _, known := range t.fields {
		if known.id == "" {
			s.Add(", CAST(" + known.column + " AS CHAR)")
		}
	}
	s.Add(" FROM " + database.Quote(t.entity.Table) + " r WHERE TRUE")
	t.entity.Parted(s, "r")
	return s
}

func (t *typeIndex) read(row database.Row) (found sourceRow, err error) {
	texts := make([]*string, len(t.fields))
	targets := []any{&found.id, &found.owner, &found.removed}
	for index, known := range t.fields {
		if known.id == "" {
			targets = append(targets, &texts[index])
		}
	}
	err = row.Scan(targets...)
	found.values = map[string]string{}
	for index, text := range texts {
		if text != nil {
			found.values[t.fields[index].key] = *text
		}
	}
	return found, err
}

func (t *typeIndex) load(ctx context.Context, ids []string) ([]sourceRow, error) {
	db, err := tenant.DB(ctx)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return database.Select(ctx, db, t.read, t.source().Add(" AND r.id IN ").AddList(ids))
}

func (t *typeIndex) scan(ctx context.Context, after string, limit int) ([]sourceRow, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := t.source()
	if after != "" {
		s.Add(" AND r.id > ?", after)
	}
	return database.Select(ctx, db, t.read, s.Add(" ORDER BY r.id LIMIT ?", limit))
}

func (t *typeIndex) addCustom(ctx context.Context, rows []sourceRow, live []string) error {
	var known []*field.Definition
	for _, one := range t.fields {
		if one.id != "" {
			known = append(known, t.set.Find(one.key).Definition)
		}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	stored, err := fields.Values(ctx, db, t.entity.Type, known, live)
	if err != nil {
		return err
	}
	for index := range rows {
		for key, value := range stored[rows[index].id] {
			if text, ok := value.(string); ok {
				rows[index].values[key] = text
			}
		}
	}
	return nil
}

func store(ctx context.Context, kind string, documents []document, now time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	headers := database.NewStatement("INSERT INTO search_index (record_type, record_id, owner_id, title, title_field, subtitle, subtitle_field, indexed_at) VALUES ")
	terms := database.NewStatement("INSERT INTO search_index_terms (record_type, record_id, field_key, position, weight, is_title_candidate, value, content) VALUES ")
	ids, separator, first := make([]string, len(documents)), "", true
	for index, one := range documents {
		ids[index] = one.id
		headers.Add(separator+"(?, ?, ?, ?, ?, ?, ?, ?)", kind, one.id, one.owner, one.shown.Title, one.shown.TitleField, one.shown.Subtitle, one.shown.SubtitleField, now)
		separator = ", "
		for _, made := range one.entries {
			if !first {
				terms.Add(", ")
			}
			first = false
			terms.Add("(?, ?, ?, ?, ?, ?, ?, ?)", kind, one.id, made.field, made.position, made.weight, made.title, made.value, made.content)
		}
	}
	headers.Add(" AS new ON DUPLICATE KEY UPDATE owner_id = new.owner_id, title = new.title, title_field = new.title_field, " +
		"subtitle = new.subtitle, subtitle_field = new.subtitle_field, indexed_at = new.indexed_at")
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := database.Run(ctx, tx, headers); err != nil {
			return err
		}
		if _, err := database.Run(ctx, tx, database.NewStatement("DELETE FROM search_index_terms WHERE record_type = ? AND record_id IN ", kind).AddList(ids)); err != nil {
			return err
		}
		_, err := database.Run(ctx, tx, terms)
		return err
	})
}

func forget(ctx context.Context, kind string, ids []string) error {
	db, err := tenant.DB(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	_, err = database.Run(ctx, db, database.NewStatement("DELETE FROM search_index WHERE record_type = ? AND record_id IN ", kind).AddList(ids))
	return err
}

func forgetStale(ctx context.Context, kind string, before time.Time) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return database.Exec(ctx, db, "DELETE FROM search_index WHERE record_type = ? AND indexed_at < ?", kind, before)
}

func phrases(words []string) string { return `"` + strings.Join(words, `" "`) + `"` }

func (f *finding) candidates(ctx context.Context) ([]candidate, error) {
	const matching = "MATCH(t.content) AGAINST(? IN BOOLEAN MODE)"
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	any := phrases(f.words)
	s := database.NewStatement("SELECT t.record_id, SUM("+matching+" * t.weight) AS score FROM search_index_terms t "+
		"JOIN search_index s ON s.record_type = t.record_type AND s.record_id = t.record_id WHERE t.record_type = ? AND t.field_key IN ", any, f.entity.Type).
		AddList(f.keys).Add(" AND "+matching, any)
	f.restrict(s)
	s.Add(" GROUP BY t.record_id")
	if len(f.words) > 1 {
		for index, word := range f.words {
			joiner := " AND "
			if index == 0 {
				joiner = " HAVING "
			}
			s.Add(joiner+"MAX("+matching+") > 0", phrases([]string{word}))
		}
	}
	return database.Select(ctx, db, func(row database.Row) (found candidate, err error) {
		return found, row.Scan(&found.id, &found.score)
	}, s.Add(fmt.Sprintf(" ORDER BY score DESC, t.record_id LIMIT %d", mostCandidates)))
}

func (f *finding) restrict(s *database.Statement) {
	if (f.entity.TeamColumn != "" || f.entity.Has(record.TeamAccess)) && f.visible.Reach != access.Organization {
		s.Add(" AND s.record_id IN (SELECT r.id FROM " + database.Quote(f.entity.Table) + " r WHERE TRUE")
		f.entity.Restrict(s, f.scope, f.visible, "r")
		s.Add(")")
		return
	}
	header := *f.entity
	header.Partition = nil
	if header.OwnerColumn != "" {
		header.OwnerColumn = "owner_id"
	}
	if header.Members != nil {
		members := *header.Members
		members.RecordKey = "record_id"
		header.Members = &members
	}
	header.RestrictBy(s, f.scope, f.visible, "s", "record_id")
}

func displays(ctx context.Context, kind string, ids []string) (map[string]display, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found := map[string]display{}
	_, err = database.Select(ctx, db, func(row database.Row) (id string, err error) {
		var shown display
		err = row.Scan(&id, &shown.Title, &shown.TitleField, &shown.Subtitle, &shown.SubtitleField)
		found[id] = shown
		return id, err
	}, database.NewStatement("SELECT record_id, title, title_field, subtitle, subtitle_field FROM search_index WHERE record_type = ? AND record_id IN ", kind).AddList(ids))
	return found, err
}

func storedEntries(ctx context.Context, kind string, ids, keys []string) (map[string][]entry, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found := map[string][]entry{}
	_, err = database.Select(ctx, db, func(row database.Row) (id string, err error) {
		var one entry
		err = row.Scan(&id, &one.field, &one.position, &one.weight, &one.title, &one.value, &one.content)
		found[id] = append(found[id], one)
		return id, err
	}, database.NewStatement("SELECT record_id, field_key, position, weight, is_title_candidate, value, content FROM search_index_terms WHERE record_type = ? AND record_id IN ", kind).
		AddList(ids).Add(" AND field_key IN ").AddList(keys).Add(" ORDER BY record_id, position"))
	return found, err
}
