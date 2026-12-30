package search

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/search"
	"aphel/fields"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
)

const (
	reindexKind   = "search.reindex"
	reindexBudget = 4 * time.Minute
	reindexBatch  = 200
	writeBatch    = 50
	objectUpdated = "custom_object.updated"
)

var fieldEvents = []string{"field.updated", "field.activated", "field.deactivated", objectUpdated}

type cursor struct {
	RecordType string    `json:"record_type"`
	After      string    `json:"after"`
	StartedAt  time.Time `json:"started_at"`
}

type reindexing struct {
	RecordType string  `json:"record_type,omitempty"`
	Cursor     *cursor `json:"cursor,omitempty"`
}

func (r reindexing) job() jobs.Job {
	key := reindexKind
	if r.RecordType != "" {
		key += ":" + r.RecordType
	}
	if r.Cursor != nil {
		key += ":" + r.Cursor.RecordType + ":" + r.Cursor.After
	}
	return jobs.Job{Kind: reindexKind, Payload: r, UniqueKey: key}
}

type typeIndex struct {
	entity *record.Entity
	set    *fields.Set
	fields []indexed
}

func indexOf(ctx context.Context, entity *record.Entity) (*typeIndex, error) {
	set, err := fields.All(ctx, entity)
	if err != nil {
		return nil, err
	}
	return &typeIndex{entity, set, indexedFields(set)}, nil
}

func (t *typeIndex) write(ctx context.Context, rows []sourceRow) (done search.Reindexed, err error) {
	var live, gone []string
	for index := range rows {
		if rows[index].removed {
			gone = append(gone, rows[index].id)
		} else {
			live = append(live, rows[index].id)
		}
	}
	if err := t.addCustom(ctx, rows, live); err != nil {
		return done, err
	}
	contents, err := loadContents(ctx, t.entity.Type, live)
	if err != nil {
		return done, err
	}
	var documents []document
	for index := range rows {
		if rows[index].removed {
			continue
		}
		described := describe(&rows[index], t.fields, contents[rows[index].id])
		if len(described.entries) == 0 {
			gone = append(gone, described.id)
			continue
		}
		documents = append(documents, described)
	}
	now := clock.Now()
	for batch := range slices.Chunk(documents, writeBatch) {
		if err := store(ctx, t.entity.Type, batch, now); err != nil {
			return done, err
		}
	}
	return search.Reindexed{Indexed: int64(len(documents)), Removed: int64(len(gone))}, forget(ctx, t.entity.Type, gone)
}

func reindexRecords(ctx context.Context, entity *record.Entity, ids []string) error {
	index, err := indexOf(ctx, entity)
	if err != nil {
		return err
	}
	rows, err := index.load(ctx, ids)
	if err != nil {
		return err
	}
	missing := slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		return slices.ContainsFunc(rows, func(row sourceRow) bool { return row.id == id })
	})
	if _, err := index.write(ctx, rows); err != nil {
		return err
	}
	return forget(ctx, entity.Type, missing)
}

func reindexType(ctx context.Context, entity *record.Entity, from cursor, deadline time.Time) (done search.Reindexed, next *cursor, err error) {
	index, err := indexOf(ctx, entity)
	if err != nil {
		return done, nil, err
	}
	for {
		rows, err := index.scan(ctx, from.After, reindexBatch)
		if err != nil {
			return done, nil, err
		}
		if len(rows) > 0 {
			from.After = rows[len(rows)-1].id
			written, err := index.write(ctx, rows)
			if err != nil {
				return done, nil, err
			}
			done.Indexed, done.Removed = done.Indexed+written.Indexed, done.Removed+written.Removed
		}
		if len(rows) < reindexBatch {
			break
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			return done, &from, nil
		}
	}
	stale, err := forgetStale(ctx, entity.Type, from.StartedAt)
	done.Removed += stale
	return done, nil, err
}

func reindexAll(ctx context.Context, wanted reindexing, deadline time.Time) (done search.Reindexed, next *cursor, err error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return done, nil, err
	}
	entities := slices.DeleteFunc(slices.Clone(registry.All()), func(entity *record.Entity) bool {
		return wanted.RecordType != "" && entity.Type != wanted.RecordType
	})
	from := cursor{StartedAt: clock.Now()}
	if wanted.Cursor != nil {
		from = *wanted.Cursor
		if start := slices.IndexFunc(entities, func(entity *record.Entity) bool { return entity.Type == from.RecordType }); start > 0 {
			entities = entities[start:]
		} else if start < 0 {
			from.After = ""
		}
	}
	for _, entity := range entities {
		from.RecordType = entity.Type
		written, paused, err := reindexType(ctx, entity, from, deadline)
		done.Indexed, done.Removed = done.Indexed+written.Indexed, done.Removed+written.Removed
		if err != nil || paused != nil {
			return done, paused, err
		}
		from.After = ""
	}
	return done, nil, nil
}

func reindex(ctx context.Context, job jobs.Reserved) error {
	var wanted reindexing
	if err := job.Read(&wanted); err != nil {
		return err
	}
	done, next, err := reindexAll(ctx, wanted, time.Now().Add(reindexBudget))
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "search reindex", "indexed", done.Indexed, "removed", done.Removed, "paused", next != nil)
	if next != nil {
		wanted.Cursor = next
		_, err = jobs.EnqueueNow(ctx, wanted.job())
	}
	return err
}

type maintenance struct{}

func (maintenance) Job() jobs.Job { return reindexing{}.job() }

func (maintenance) Rebuild(ctx context.Context) (search.Reindexed, error) {
	done, _, err := reindexAll(ctx, reindexing{}, time.Time{})
	return done, err
}

func consume(ctx context.Context, event change.Event) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	refreshes, listened, err := affected(ctx, event)
	if err != nil {
		return err
	}
	var payload struct {
		RecordType any `json:"record_type"`
		Merged     any `json:"merged_id"`
	}
	if !listened && len(event.Payload) > 0 && json.Unmarshal(event.Payload, &payload) != nil {
		payload.RecordType, payload.Merged = nil, nil
	}
	switch {
	case listened:
	case slices.Contains(fieldEvents, event.Type):
		if kind, ok := payload.RecordType.(string); ok {
			refreshes = []search.Refresh{{Type: kind}}
		}
	case event.Record != nil:
		ids := []string{event.Record.ID}
		text, _ := payload.Merged.(string)
		if merged, ok := clock.ParseID(text); ok {
			ids = append(ids, merged)
		}
		refreshes = []search.Refresh{{Type: event.Record.Type, IDs: ids}}
	}
	for _, refresh := range refreshes {
		if err := apply(ctx, registry, refresh); err != nil {
			return err
		}
	}
	return nil
}

func apply(ctx context.Context, registry *record.Registry, refresh search.Refresh) error {
	if refresh.Type == "" {
		_, err := jobs.EnqueueNow(ctx, reindexing{}.job())
		return err
	}
	entity := registry.Find(refresh.Type)
	if entity == nil {
		return nil
	}
	if len(refresh.IDs) > 0 {
		return reindexRecords(ctx, entity, refresh.IDs)
	}
	_, err := jobs.EnqueueNow(ctx, reindexing{RecordType: entity.Type}.job())
	return err
}
