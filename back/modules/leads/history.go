package leads

import (
	"context"
	"math"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

const stagePriority = 40

type passageActor struct {
	Type string  `json:"type"`
	ID   *string `json:"id"`
	Name *string `json:"name"`
}

type Passage struct {
	ID        string        `json:"id"`
	From      *string       `json:"from_stage"`
	To        string        `json:"to_stage"`
	EnteredAt clock.Moment  `json:"entered_at"`
	LeftAt    *clock.Moment `json:"left_at"`
	Days      *float64      `json:"days_in_stage"`
	Actor     passageActor  `json:"actor"`
}

func daysBetween(entered, left clock.Moment) float64 {
	return math.Trunc(max(left.Sub(entered.Time).Seconds(), 0)) / 86_400
}

func recordMissing() error {
	return fault.New(fault.NotFound, "record_not_found", "record was not found")
}

func readable(ctx context.Context, kind string) (*record.Entity, error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, recordMissing()
	}
	if err := access.Require(ctx, entity.Read); err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return nil, err
	}
	if known := set.Active(stageField); known == nil || known.Access == fields.Hidden {
		return nil, fault.New(fault.Forbidden, "", "the lifecycle stage field is not readable")
	}
	return entity, nil
}

func historyOf(ctx context.Context, kind, written string) ([]Passage, error) {
	if sideTables[kind] == "" {
		return nil, recordMissing()
	}
	entity, err := readable(ctx, kind)
	if err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, recordMissing()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if visible, err := query.Visible(ctx, db, entity, id); err != nil {
		return nil, err
	} else if !visible {
		return nil, recordMissing()
	}
	found, err := historyRows(ctx, kind, id)
	for index := range found {
		if left := found[index].LeftAt; left != nil {
			found[index].Days = new(daysBetween(found[index].EnteredAt, *left))
		}
	}
	return found, err
}

func moved(ctx context.Context, tx *database.Tx, subject change.Ref, from, to *string) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	return (&move{subject, from, to, change.ActorOf(scope)}).record(ctx, tx, clock.Now())
}

func stageText(value any) *string {
	written, _ := value.(string)
	return trimmed(&written)
}

func same(left, right *string) bool {
	return left == right || left != nil && right != nil && *left == *right
}

func followStage(ctx context.Context, tx *database.Tx, write *record.Write) error {
	changed := write.Changed(stageField)
	if changed == nil {
		return nil
	}
	from, to := stageText(changed.Old), stageText(changed.New)
	if same(from, to) {
		return nil
	}
	if to != nil {
		options, err := optionsOf(ctx, write.Record.Type)
		if err != nil {
			return err
		}
		if !options.active(*to) {
			return fault.Field("invalid "+write.Record.Type, stageField, notActive)
		}
	}
	return moved(ctx, tx, write.Record, from, to)
}

var following = &record.Hooks{
	Priority: stagePriority, Types: []string{people.Record, organizations.Record}, Validating: followStage, Purged: forget,
	Deleted: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
		return moved(ctx, tx, subject, nil, nil)
	},
	Restored: func(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref) error {
		stage, _, err := stageIn(ctx, tx, entity, subject.ID)
		if err != nil || stage == nil {
			return err
		}
		return moved(ctx, tx, subject, nil, stage)
	},
}

type mergeHistory struct{}

func (mergeHistory) Stage(ctx context.Context, tx *database.Tx, kind, id string) (stage *string, found bool, err error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled || sideTables[kind] == "" {
		return nil, false, err
	}
	return stageIn(ctx, tx, entity, id)
}

func (mergeHistory) Changed(ctx context.Context, tx *database.Tx, subject change.Ref, before, after *string) error {
	if sideTables[subject.Type] == "" || same(before, after) {
		return nil
	}
	return moved(ctx, tx, subject, before, after)
}

func captured(ctx context.Context, kind string) (map[string]any, error) {
	if kind != people.Record {
		return nil, nil
	}
	options, err := optionsOf(ctx, kind)
	if err != nil || !options.active(leadStage) {
		return nil, err
	}
	return map[string]any{stageField: leadStage}, nil
}
