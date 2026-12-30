package formulas

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/field"
	"aphel/fields"
	"aphel/jobs"
	"aphel/module"
	"aphel/period"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

var (
	fieldEvents = []string{"field.created", "field.updated", "field.activated"}
	linkEvents  = []string{"record.linked", "record.unlinked"}
)

func triggers(ctx context.Context, eventType string) bool {
	return slices.Contains(fieldEvents, eventType) || slices.Contains(linkEvents, eventType) || module.RecordEvent(ctx, eventType)
}

type recalculation struct {
	RecordType string `json:"record_type"`
	Strict     bool   `json:"strict,default"`
	Depth      int    `json:"depth,default"`
}

func (r recalculation) job() jobs.Job { return jobs.Job{Kind: recalculateKind, Payload: r} }

type occurrence struct {
	FieldType  string `json:"field_type"`
	RecordType string `json:"record_type"`
	Target     *struct {
		Type string `json:"record_type"`
		ID   string `json:"record_id"`
	} `json:"target"`
	Changes []change.Field `json:"changes"`
}

func consume(ctx context.Context, event change.Event) error {
	ctx = access.With(ctx, access.System())
	var happened occurrence
	_ = json.Unmarshal(event.Payload, &happened)
	if slices.Contains(fieldEvents, event.Type) {
		if happened.FieldType != field.Formula || happened.RecordType == "" {
			return nil
		}
		_, err := jobs.EnqueueNow(ctx, recalculation{happened.RecordType, true, 0}.job())
		return err
	}
	if event.Record == nil {
		return nil
	}
	plans, err := allPlans(ctx)
	if err != nil || len(plans) == 0 {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil || registry.Find(event.Record.Type) == nil {
		return err
	}
	if err := propagate(ctx, plans, *event.Record, happened.Changes); err != nil {
		return err
	}
	if target := happened.Target; target != nil && slices.Contains(linkEvents, event.Type) && registry.Find(target.Type) != nil {
		if err := propagate(ctx, plans, change.Ref{Type: target.Type, ID: target.ID}, nil); err != nil {
			return err
		}
	}
	if !strings.HasSuffix(event.Type, ".deleted") {
		return nil
	}
	return recalculateLinked(ctx, plans, event.Record.Type)
}

func allPlans(ctx context.Context) ([]*plan, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	kinds, err := typesWithFormulas(ctx, db)
	if err != nil || len(kinds) == 0 {
		return nil, err
	}
	known, err := newWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	var plans []*plan
	for _, kind := range kinds {
		entity := known.registry.Find(kind)
		if entity == nil {
			continue
		}
		described, err := known.subject(ctx, entity)
		if err != nil {
			return nil, err
		}
		plans = append(plans, planOf(described))
	}
	return plans, nil
}

func recalculateLinked(ctx context.Context, plans []*plan, kind string) error {
	for _, dependent := range plans {
		linked := slices.ContainsFunc(dependent.over(kind), func(known *relation) bool { return known.path.Kind == record.Relationship })
		if !linked {
			continue
		}
		if _, err := jobs.EnqueueNow(ctx, recalculation{dependent.entity.Type, false, 0}.job()); err != nil {
			return err
		}
	}
	return nil
}

type wave struct {
	kind  string
	ids   []string
	depth int
}

func propagate(ctx context.Context, plans []*plan, start change.Ref, changes []change.Field) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	visited := map[change.Ref]bool{}
	for queue := []wave{{start.Type, []string{start.ID}, 0}}; len(queue) > 0; {
		current := queue[0]
		queue = queue[1:]
		ids := slices.DeleteFunc(current.ids, func(id string) bool {
			reached := change.Ref{Type: current.kind, ID: id}
			seen := visited[reached]
			visited[reached] = true
			return seen
		})
		if len(ids) == 0 {
			continue
		}
		for _, own := range plans {
			if own.entity.Type != current.kind {
				continue
			}
			if err := own.recalculate(ctx, ids, false); err != nil {
				return err
			}
		}
		if current.depth >= deepest {
			continue
		}
		for _, dependent := range plans {
			for _, known := range dependent.over(current.kind) {
				parents, err := parentsOf(ctx, db, known, ids)
				if err != nil {
					return err
				}
				if current.depth == 0 {
					parents = append(parents, formerParents(known, changes)...)
				}
				if len(parents) > 0 {
					queue = append(queue, wave{dependent.entity.Type, parents, current.depth + 1})
				}
			}
		}
	}
	return nil
}

func formerParents(known *relation, changes []change.Field) (found []string) {
	if known.path.Kind != record.HasMany {
		return nil
	}
	for _, changed := range changes {
		system := known.target.Field(changed.Field)
		if system == nil || system.StoredIn() != known.path.IDColumn {
			continue
		}
		written, _ := changed.Old.(string)
		if id, ok := clock.ParseID(written); ok {
			found = append(found, id)
		}
	}
	return found
}

func recalculateType(ctx context.Context, job jobs.Reserved) error {
	var wanted recalculation
	if err := job.Read(&wanted); err != nil {
		return err
	}
	ctx = access.With(ctx, access.System())
	known, err := newWorkspace(ctx)
	if err != nil {
		return err
	}
	known.load = fields.Fresh
	entity := known.registry.Find(wanted.RecordType)
	if entity == nil {
		return nil
	}
	described, err := known.subject(ctx, entity)
	if err != nil {
		return err
	}
	if err := planOf(described).recalculateAll(ctx, wanted.Strict); err != nil || wanted.Depth >= deepest {
		return err
	}
	plans, err := allPlans(ctx)
	if err != nil {
		return err
	}
	for _, parent := range plans {
		if parent.entity.Type == wanted.RecordType || len(parent.over(wanted.RecordType)) == 0 {
			continue
		}
		if _, err := jobs.EnqueueNow(ctx, recalculation{parent.entity.Type, false, wanted.Depth + 1}.job()); err != nil {
			return err
		}
	}
	return nil
}

func daily(ctx context.Context, _ jobs.Reserved) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	kinds, err := typesWithFormulas(ctx, db)
	if err != nil || len(kinds) == 0 {
		return err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return err
	}
	if first, err := markDailyRun(ctx, db, period.LocalDay(clock.Now(), zone)); err != nil || !first {
		return err
	}
	for _, kind := range kinds {
		if _, err := jobs.EnqueueNow(ctx, recalculation{kind, false, deepest}.job()); err != nil {
			return err
		}
	}
	return nil
}
