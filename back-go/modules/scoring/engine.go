package scoring

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

const (
	recalculateJob = "scoring.recalculate"
	decayJob       = "scoring.decay"
	bandEvent      = "score.band_changed"
	companyEvent   = "score.company_band_changed"
	batch          = 100
	mostTargets    = 1000
)

type affected map[string]map[string]bool

func (a affected) add(kind string, ids ...string) {
	if a[kind] == nil {
		a[kind] = map[string]bool{}
	}
	for _, id := range ids {
		a[kind][id] = true
	}
}

func observe(ctx context.Context, event change.Event) error {
	known, err := everyModel(ctx)
	if err != nil || len(known) == 0 {
		return err
	}
	touched := affected{}
	if found := hitOf(&event); found != nil {
		err = inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			_, err := recordSignals(ctx, tx, found.records, found.signal, found.source, &event.ID, event.OccurredAt)
			return err
		})
		for _, subject := range found.records {
			touched.add(subject.Type, subject.ID)
		}
	} else if kind, action, moves := lifecycleOf(event.Type); moves && event.Record != nil && event.Record.Type == kind {
		if action == purgedAction || action == deletedAction {
			err = inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
				return forget(ctx, tx, *event.Record, action == purgedAction)
			})
		} else {
			touched.add(kind, event.Record.ID)
		}
		if kind == people.Record {
			touched.add(organizations.Record, changedCompanies(event.Payload)...)
		}
	}
	if err != nil {
		return err
	}
	return recalculateTouched(ctx, slices.DeleteFunc(known, func(model Model) bool { return !model.Active }), touched)
}

func inTransaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func recalculateTouched(ctx context.Context, active []Model, touched affected) error {
	companies := slices.ContainsFunc(active, func(model Model) bool { return model.RecordType == organizations.Record })
	if persons := touched[people.Record]; companies && len(persons) > 0 {
		links, found, err := module.Provider[people.PrimaryOrganizations](ctx)
		if err != nil {
			return err
		}
		if found {
			linked, err := links.ByPeople(access.With(ctx, access.System()), slices.Collect(maps.Keys(persons)), true)
			if err != nil {
				return err
			}
			for _, link := range linked {
				touched.add(organizations.Record, link.OrganizationID)
			}
		}
	}
	for index := range active {
		ids := slices.Sorted(maps.Keys(touched[active[index].RecordType]))
		if err := active[index].recalculateRecords(ctx, ids); err != nil {
			return err
		}
	}
	return nil
}

func (m *Model) entity(ctx context.Context) (*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return registry.Require(m.RecordType)
}

func matching(ctx context.Context, entity *record.Entity, filter *query.Filter, ids []string) ([]string, error) {
	ctx = access.With(ctx, access.System())
	plan, err := query.Prepare(ctx, entity, &query.Query{Filter: filter, Archived: query.WithArchived})
	if err != nil {
		if fault.From(err).Kind != fault.Validation {
			return nil, err
		}
		slog.WarnContext(ctx, "scoring profile filter could not be resolved", "record_type", entity.Type, "error", err)
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := plan.IDs()
	if len(ids) > 0 {
		s.Add(" AND r.id IN ").AddList(ids)
	}
	return database.Select(ctx, db, database.Value[string], s)
}

func (m *Model) matches(ctx context.Context, entity *record.Entity, ids []string) (map[string]map[string]bool, error) {
	matched := map[string]map[string]bool{}
	for index := range m.Criteria {
		criterion := &m.Criteria[index]
		if criterion.Kind != profile || criterion.Filter == nil {
			continue
		}
		found, err := matching(ctx, entity, criterion.Filter, ids)
		if err != nil {
			return nil, err
		}
		for _, id := range found {
			if matched[id] == nil {
				matched[id] = map[string]bool{}
			}
			matched[id][criterion.ID] = true
		}
	}
	return matched, nil
}

func (m *Model) recalculateRecords(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	entity, err := m.entity(ctx)
	if err != nil {
		return err
	}
	for chunk := range slices.Chunk(ids, batch) {
		matched, err := m.matches(ctx, entity, chunk)
		if err != nil {
			return err
		}
		if err := m.score(ctx, entity, chunk, matched); err != nil {
			return err
		}
	}
	return nil
}

func (m *Model) recalculate(ctx context.Context) error {
	entity, err := m.entity(ctx)
	if err != nil {
		return err
	}
	now := clock.Now()
	matched, err := m.matches(ctx, entity, nil)
	if err != nil {
		return err
	}
	ids := slices.Collect(maps.Keys(matched))
	reached, err := m.reached(ctx, now)
	if err != nil {
		return err
	}
	earlier, err := scoredRecords(ctx, m.ID)
	if err != nil {
		return err
	}
	ids = slices.Concat(ids, reached, earlier)
	slices.Sort(ids)
	for chunk := range slices.Chunk(slices.Compact(ids), batch) {
		if err := m.score(ctx, entity, chunk, matched); err != nil {
			return err
		}
	}
	return markRecalculated(ctx, m.ID, now)
}

func (m *Model) reached(ctx context.Context, now time.Time) ([]string, error) {
	signals, since := m.signals(), m.since(now)
	if len(signals) == 0 {
		return nil, nil
	}
	ids, err := signalled(ctx, m.RecordType, signals, since)
	if err != nil || m.RecordType != organizations.Record {
		return ids, err
	}
	links, found, err := module.Provider[people.PrimaryOrganizations](ctx)
	if err != nil || !found {
		return ids, err
	}
	persons, err := signalled(ctx, people.Record, signals, since)
	if err != nil {
		return nil, err
	}
	for chunk := range slices.Chunk(persons, mostTargets) {
		linked, err := links.ByPeople(access.With(ctx, access.System()), chunk, false)
		if err != nil {
			return nil, err
		}
		for _, link := range linked {
			ids = append(ids, link.OrganizationID)
		}
	}
	return ids, nil
}

func (m *Model) occurrences(ctx context.Context, ids []string, now time.Time) (map[string][]occurrence, error) {
	signals, since := m.signals(), m.since(now)
	if len(signals) == 0 || len(ids) == 0 {
		return nil, nil
	}
	own, err := happened(ctx, m.RecordType, ids, signals, since)
	if err != nil {
		return nil, err
	}
	grouped := map[string][]occurrence{}
	for _, one := range own {
		grouped[one.record] = append(grouped[one.record], one)
	}
	if m.RecordType != organizations.Record {
		return grouped, nil
	}
	links, found, err := module.Provider[people.PrimaryOrganizations](ctx)
	if err != nil || !found {
		return grouped, err
	}
	for after := ""; ; {
		linked, err := links.PeoplePage(access.With(ctx, access.System()), ids, after)
		if err != nil || len(linked) == 0 {
			return grouped, err
		}
		company, persons := make(map[string]string, len(linked)), make([]string, len(linked))
		for index, link := range linked {
			company[link.PersonID], persons[index] = link.OrganizationID, link.PersonID
		}
		theirs, err := happened(ctx, people.Record, persons, signals, since)
		if err != nil {
			return nil, err
		}
		for _, one := range theirs {
			owner := company[one.record]
			grouped[owner] = append(grouped[owner], one)
		}
		if after = persons[len(persons)-1]; len(linked) < mostTargets {
			return grouped, nil
		}
	}
}

func (m *Model) score(ctx context.Context, entity *record.Entity, ids []string, matched map[string]map[string]bool) error {
	now := clock.Now()
	existing, err := matching(ctx, entity, nil, ids)
	if err != nil {
		return err
	}
	happened, err := m.occurrences(ctx, existing, now)
	if err != nil {
		return err
	}
	slices.Sort(existing)
	computed := make([]*result, 0, len(ids))
	for _, id := range ids {
		if _, exists := slices.BinarySearch(existing, id); exists {
			computed = append(computed, m.calculate(id, matched[id], happened[id], now))
		} else {
			computed = append(computed, nil)
		}
	}
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error { return m.persist(ctx, tx, ids, computed) })
}

func (m *Model) persist(ctx context.Context, tx *database.Tx, ids []string, computed []*result) error {
	previous, err := lockScores(ctx, tx, m.ID, ids)
	if err != nil {
		return err
	}
	var (
		removed []string
		saved   []*result
	)
	for index, id := range ids {
		before, found := previous[id], computed[index]
		if found == nil || found.blank() {
			if before != nil {
				removed = append(removed, id)
			}
		} else if before == nil || !before.same(found) {
			saved = append(saved, found)
		}
		if found == nil {
			continue
		}
		if err := m.announce(ctx, tx, before, found); err != nil {
			return err
		}
	}
	if err := saveScores(ctx, tx, m, saved); err != nil {
		return err
	}
	return deleteScores(ctx, tx, m.ID, removed)
}

func (m *Model) announce(ctx context.Context, tx *database.Tx, before, after *result) error {
	if before == nil {
		before = &result{band: cold}
	}
	if before.band == after.band {
		return nil
	}
	direction := "down"
	if ranks[after.band] > ranks[before.band] {
		direction = "up"
	}
	mutation := change.Mutation{
		Record: &change.Ref{Type: m.RecordType, ID: after.record}, Type: bandEvent,
		Changes: []change.Field{
			{Field: "score." + m.Key, Old: before.score, New: after.score},
			{Field: "score_band." + m.Key, Old: before.band, New: after.band},
		},
		Payload: map[string]any{
			"model": m.summary(), "model_key": m.Key, "record_type": m.RecordType, "record_id": after.record,
			"old_band": before.band, "new_band": after.band, "band": after.band, "direction": direction, "old_score": before.score, "score": after.score,
			"changes": []change.Field{{Field: "score_band", Old: before.band, New: after.band}},
		},
	}
	if m.RecordType == organizations.Record {
		mutation.Type = companyEvent
	}
	return change.Record(ctx, tx, mutation)
}

func recalculateAsked(ctx context.Context, job jobs.Reserved) error {
	var asked struct {
		RecordType string `json:"record_type"`
		RecordID   string `json:"record_id"`
		ModelID    string `json:"model_id"`
	}
	if err := job.Read(&asked); err != nil {
		return err
	}
	if asked.RecordType != "" && asked.RecordID != "" {
		id, valid := clock.ParseID(asked.RecordID)
		if !valid {
			return fault.New(fault.Validation, "", "record_id must be a valid UUID")
		}
		active, err := activeModels(ctx)
		if err != nil {
			return err
		}
		touched := affected{}
		touched.add(asked.RecordType, id)
		return recalculateTouched(ctx, active, touched)
	}
	id, valid := clock.ParseID(asked.ModelID)
	if !valid {
		return nil
	}
	model, err := modelByID(ctx, id)
	if err != nil || model == nil || !model.Active {
		return err
	}
	return model.recalculate(ctx)
}

func decay(ctx context.Context, _ jobs.Reserved) error {
	active, err := activeModels(ctx)
	for index := range active {
		if err = active[index].recalculate(ctx); err != nil {
			break
		}
	}
	if err != nil {
		slog.WarnContext(ctx, "scoring decay failed", "error", err)
	}
	return nil
}
