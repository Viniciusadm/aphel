package workflow

import (
	"time"

	"aphel/change"
	"aphel/fields"
	"aphel/query"
	"aphel/record"
)

const RottingTightened = "pipeline_stage.rotting_tightened"

type Rotting struct {
	DaysInStage int
	RottingDays *int
	RottingAt   *time.Time
	IsRotting   bool
}

func RottingOf(open bool, entered time.Time, days *int, now time.Time) Rotting {
	state := Rotting{DaysInStage: int(now.Sub(entered) / (24 * time.Hour)), RottingDays: days}
	if open && days != nil {
		at := entered.AddDate(0, 0, *days)
		state.RottingAt, state.IsRotting = &at, !at.After(now)
	}
	return state
}

func StaleFilter(withoutLimit ...query.Filter) *query.Filter {
	fallback := append([]query.Filter{*query.Where(RottingAtField, "is_empty", nil)}, withoutLimit...)
	return query.Or(*query.Where(IsRottingField, "eq", true), *query.And(fallback...))
}

func CatchUpFilter(stageID string) *query.Filter {
	rotting := query.Where(IsRottingField, "eq", true)
	if stageID == "" {
		return rotting
	}
	return query.And(*rotting, *query.Where("stage_id", "eq", stageID))
}

type StageChange struct {
	From string
	To   string
}

func ChangeOf(write *record.Write) *StageChange {
	mapping, staged := MappingOf(write.Entity)
	if !staged {
		return nil
	}
	if write.Mode == record.Creating {
		to, _ := ValueIn(write.Values, mapping.StageField).(string)
		return &StageChange{To: to}
	}
	changed := Changed(write, mapping.StageField)
	if changed == nil {
		return nil
	}
	from, _ := changed.Old.(string)
	to, _ := changed.New.(string)
	return &StageChange{from, to}
}

func Changed(write *record.Write, key string) *change.Field {
	if changed := write.Changed(key); changed != nil {
		return changed
	}
	return write.Changed(fields.CustomPath(key))
}

func ValueIn(values map[string]any, key string) any {
	if value, found := values[key]; found {
		return value
	}
	custom, _ := values[fields.CustomPrefix].(map[string]any)
	return custom[key]
}
