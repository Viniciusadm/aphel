package formulas

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/formula"
	"aphel/period"
	"aphel/query"
	"aphel/tenant"
)

const (
	batch       = 200
	deepest     = 3
	mostRetries = 3
	retryDelay  = 50 * time.Millisecond
)

type evaluated struct {
	results  map[string]any
	previous map[string]any
}

type reading struct {
	system []*fields.Resolved
	custom []*field.Definition
}

func (p *plan) reads(needed map[string]bool) reading {
	var found reading
	for _, key := range slices.Sorted(maps.Keys(needed)) {
		switch known := p.find(key); {
		case known == nil || known.IsFormula():
		case known.System != nil:
			found.system = append(found.system, known)
		default:
			found.custom = append(found.custom, known.Definition)
		}
	}
	return found
}

func (p *plan) needed() map[string]bool {
	needed := map[string]bool{}
	for _, known := range p.steps {
		if known.compiled != nil {
			maps.Copy(needed, known.compiled.Fields)
		}
	}
	return needed
}

func (p *plan) compute(values *formula.Values) map[string]any {
	results := map[string]any{}
	for _, known := range p.steps {
		var result any
		if known.compiled != nil {
			result = resultOf(known.definition, known.compiled.Expression.Evaluate(values))
		}
		values.Fields[known.definition.Key], results[known.definition.ID] = result, result
	}
	return results
}

func (p *plan) evaluate(ctx context.Context, ids []string) (map[string]evaluated, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	reads := p.reads(p.needed())
	rows, err := systemValues(ctx, db, scope, p.entity, reads.system, ids)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	live := make([]string, len(rows))
	for index := range rows {
		live[index] = rows[index].id
	}
	wanted := slices.Clone(reads.custom)
	for _, known := range p.steps {
		if known.definition.ID != "" {
			wanted = append(wanted, known.definition)
		}
	}
	stored, err := fields.Raw(ctx, db, p.entity.Type, wanted, live)
	if err != nil {
		return nil, err
	}
	measured, err := p.measure(ctx, db, scope, p.aggregates(), live)
	if err != nil {
		return nil, err
	}
	today := period.LocalDay(clock.Now(), zone)
	found := make(map[string]evaluated, len(rows))
	for index := range rows {
		id := rows[index].id
		values := &formula.Values{Fields: map[string]any{}, Aggregates: measured.of(id), Today: today}
		for place, known := range reads.system {
			if cell := rows[index].cells[place]; cell != nil {
				values.Fields[known.Key] = fromColumn(known.Definition, *cell, zone)
			}
		}
		for _, known := range reads.custom {
			values.Fields[known.Key] = fromStored(known, stored[id][known.Key], zone)
		}
		found[id] = evaluated{p.compute(values), stored[id]}
	}
	return found, nil
}

type measures map[formula.Aggregate]map[string]any

func (m measures) of(id string) map[formula.Aggregate]any {
	found := make(map[formula.Aggregate]any, len(m))
	for aggregate, records := range m {
		value, known := records[id]
		if !known {
			value = aggregate.Default()
		}
		found[aggregate] = value
	}
	return found
}

func (p *plan) measure(ctx context.Context, q database.Querier, scope *access.Scope, wanted map[formula.Aggregate]bool, ids []string) (measures, error) {
	found := measures{}
	for aggregate := range wanted {
		known := p.relation(aggregate.Relation)
		if known == nil || aggregate.Field != "" && known.field(aggregate.Field) == nil {
			continue
		}
		var err error
		if found[aggregate], err = aggregateOver(ctx, q, scope, known, aggregate, ids); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func (p *plan) recalculate(ctx context.Context, ids []string, strict bool) error {
	if len(p.steps) == 0 || len(ids) == 0 {
		return nil
	}
	for attempt := 1; ; attempt++ {
		err := p.write(ctx, ids, strict)
		if attempt > mostRetries || !database.Contended(err) {
			return err
		}
		slog.DebugContext(ctx, "formula recalculation retried", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(retryDelay * time.Duration(attempt)):
		}
	}
}

func (p *plan) write(ctx context.Context, ids []string, strict bool) error {
	found, err := p.evaluate(ctx, ids)
	if err != nil {
		return err
	}
	var writes []fields.Derived
	for id, evaluated := range found {
		for _, known := range p.steps {
			value, previous := storable(evaluated.results[known.definition.ID]), evaluated.previous[known.definition.Key]
			if value == nil && (previous != nil || strict) || value != nil && !same(previous, value) {
				writes = append(writes, fields.Derived{RecordID: id, Field: known.definition, Value: value})
			}
		}
	}
	if len(writes) == 0 {
		return nil
	}
	slices.SortFunc(writes, func(a, b fields.Derived) int {
		return cmp.Or(cmp.Compare(a.RecordID, b.RecordID), cmp.Compare(a.Field.ID, b.Field.ID))
	})
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return fields.SaveDerived(ctx, tx, p.entity.Type, writes)
	})
}

func (p *plan) recalculateAll(ctx context.Context, strict bool) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	for after := ""; ; {
		ids, err := liveIDs(ctx, db, scope, p.entity, after)
		if err != nil || len(ids) == 0 {
			return err
		}
		if err := p.recalculate(ctx, ids, strict); err != nil || len(ids) < batch {
			return err
		}
		after = ids[len(ids)-1]
	}
}
