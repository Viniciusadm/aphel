package objects

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/record"
	"aphel/records"
)

type link struct {
	side
	target string
}

type links []link

type linking struct {
	relationships []Relationship
	kind          string
	problems      *fault.Problems
}

func (l *linking) sides() []side {
	var found []side
	for index := range l.relationships {
		for _, end := range l.relationships[index].sides() {
			if end.source() == l.kind {
				found = append(found, end)
			}
		}
	}
	return found
}

func written(value any) ([]string, bool) {
	switch value := value.(type) {
	case nil:
		return nil, true
	case string:
		return []string{value}, true
	case []any:
		ids := make([]string, len(value))
		for index, item := range value {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			ids[index] = text
		}
		return ids, true
	}
	return nil, false
}

func (l *linking) links(ctx context.Context, tx *database.Tx, given record.Values) (links, error) {
	ends := map[string]side{}
	for _, end := range l.sides() {
		if _, known := ends[end.key()]; !known {
			ends[end.key()] = end
		}
	}
	var found links
	linked := map[string]bool{}
	for _, key := range slices.Sorted(maps.Keys(given)) {
		end, known := ends[key]
		if !known {
			l.problems.Check("relations."+key, "is not a relation of this object")
			continue
		}
		targets, err := l.targets(ctx, tx, end, given[key])
		if err != nil {
			return nil, err
		}
		for _, target := range targets {
			found, linked[key] = append(found, link{end, target}), true
		}
	}
	for _, end := range l.sides() {
		if end.inverse && end.Required && !linked[end.key()] {
			l.problems.Check("relations."+end.key(), "is required")
		}
	}
	return found, nil
}

func (l *linking) targets(ctx context.Context, tx *database.Tx, end side, value any) ([]string, error) {
	path := "relations." + end.key()
	texts, ok := written(value)
	switch {
	case !ok:
		l.problems.Check(path, "must be a record id or a list of record ids")
		return nil, nil
	case end.single() && len(texts) > 1:
		l.problems.Check(path, "accepts a single record")
		return nil, nil
	case len(texts) > mostLinks:
		l.problems.Check(path, fmt.Sprintf("accepts at most %d records", mostLinks))
		return nil, nil
	}
	var ids []string
	for _, text := range texts {
		if id, ok := clock.ParseID(text); ok {
			ids = append(ids, id)
		} else {
			l.problems.Check(path, "must contain record ids")
		}
	}
	readable, err := fields.Existing(ctx, tx, end.target(), ids)
	if fault.Forbids(err) {
		readable, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	var found []string
	for _, id := range ids {
		if slices.Contains(readable, id) {
			found = append(found, id)
		} else {
			l.problems.Check(path, "references a record that does not exist or you cannot access")
		}
	}
	return found, nil
}

func (l links) store(ctx context.Context, tx *database.Tx, write *record.Write) error {
	now := clock.Now()
	for _, known := range l {
		from, to := known.ends(write.Record.ID, known.target)
		if full, err := occupied(ctx, tx, known.Relationship, from, to); err != nil {
			return err
		} else if full {
			return fault.Field(invalidRecord, "relations."+known.key(), taken)
		}
		if _, err := insertLink(ctx, tx, known.ID, from, to, now); err != nil {
			return err
		}
		write.Changes = append(write.Changes, change.Field{Field: "relations." + known.key(), New: reference(known.side.target(), known.target)})
	}
	return nil
}

func insertLink(ctx context.Context, tx *database.Tx, relationship, from, to string, now time.Time) (bool, error) {
	added, err := database.Exec(ctx, tx, "INSERT IGNORE INTO record_relations (relationship_id, from_id, to_id, created_by, created_at) VALUES (?, ?, ?, ?, ?)",
		relationship, from, to, records.Creator(ctx), now)
	return added > 0, err
}
