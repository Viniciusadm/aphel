package flow

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"time"

	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/fields"
	"aphel/jobs"
	"aphel/query"
)

const (
	DateRelative = "time.date_relative"
	RecordStale  = "time.record_stale"
	Scheduled    = "time.schedule"
	SameStage    = "same_stage"

	CreatedAt = "created_at"

	LongestStop     = 3650
	ShortestCadence = 15

	checkedOccurrences = 8
	savedFilterField   = "segment"
)

type stop struct {
	field    string
	fallback string
}

var (
	stops = map[string]stop{
		"no_update": {field: "updated_at"}, "no_activity": {"last_activity_at", CreatedAt}, SameStage: {field: "stage_entered_at"},
	}
	timeOfDay = regexp.MustCompile(`^([0-9]{1,2}):([0-9]{1,2})$`)
)

func check(problems *fault.Problems, option, message string) {
	problems.Check("trigger."+option, message)
}

func onlyOptions(spec *automation.TriggerSpec, problems *fault.Problems, allowed ...string) {
	for _, key := range slices.Sorted(maps.Keys(spec.Options)) {
		if !slices.Contains(allowed, key) {
			check(problems, key, "is not an option of this trigger")
		}
	}
}

func ParsePlan(spec *automation.TriggerSpec) (plan *automation.Plan, problems fault.Problems, builtin bool) {
	plan = &automation.Plan{}
	switch spec.Type {
	case DateRelative:
		plan.Due = datePlan(spec, &problems)
	case RecordStale:
		plan.Due = stalePlan(spec, &problems)
	case Scheduled:
		plan.Schedule = schedulePlan(spec, &problems)
	default:
		return nil, nil, false
	}
	if len(problems) > 0 {
		return nil, problems, true
	}
	return plan, nil, true
}

func datePlan(spec *automation.TriggerSpec, problems *fault.Problems) *automation.Due {
	onlyOptions(spec, problems, "field", "offset", "at")
	due := &automation.Due{Field: spec.Text("field")}
	if due.Field == "" {
		check(problems, "field", "is required")
	}
	valid := false
	switch written := spec.Options["offset"].(type) {
	case nil:
		valid = true
	case string:
		due.Offset, valid = automation.ParseOffset(written)
	}
	if !valid {
		check(problems, "offset", automation.OffsetProblem)
	}
	valid = false
	switch written := spec.Options["at"].(type) {
	case nil:
		valid = true
	case string:
		due.At = parseTimeOfDay(written)
		valid = due.At != nil
	}
	if !valid {
		check(problems, "at", "must be a time of day in the format HH:MM")
	}
	return due
}

func parseTimeOfDay(written string) *time.Duration {
	parts := timeOfDay.FindStringSubmatch(trimmed(written))
	if parts == nil {
		return nil
	}
	hours, _ := strconv.Atoi(parts[1])
	minutes, _ := strconv.Atoi(parts[2])
	if hours > 23 || minutes > 59 {
		return nil
	}
	at := time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute
	return &at
}

func StopField(spec *automation.TriggerSpec) string { return stops[spec.Text("mode")].field }

func stalePlan(spec *automation.TriggerSpec, problems *fault.Problems) *automation.Due {
	onlyOptions(spec, problems, "mode", "days")
	mode, known := stops[spec.Text("mode")]
	if !known {
		check(problems, "mode", "must be no_update, no_activity or same_stage")
	}
	days, whole := spec.Options["days"].(int64)
	if !whole || days < 1 || days > LongestStop {
		check(problems, "days", fmt.Sprintf("must be an integer between 1 and %d", LongestStop))
	}
	return &automation.Due{Field: mode.field, Fallback: mode.fallback, Offset: time.Duration(days) * oneDay}
}

func schedulePlan(spec *automation.TriggerSpec, problems *fault.Problems) *automation.Schedule {
	onlyOptions(spec, problems, "cron", "filter", "segment_id")
	schedule := &automation.Schedule{Expression: spec.Text("cron")}
	if schedule.Expression == "" {
		check(problems, "cron", "is required")
	} else if cron, err := jobs.ParseCron(schedule.Expression); err != nil {
		check(problems, "cron", fault.From(err).Public())
	} else if tooFrequent(cron) {
		check(problems, "cron", fmt.Sprintf("occurrences must be at least %d minutes apart", ShortestCadence))
	}
	if written := spec.Options["filter"]; written != nil {
		filter, err := query.ParseFilter(written)
		if err != nil {
			check(problems, "filter", "is invalid: "+err.Error())
		}
		schedule.Filter = filter
	}
	if written := spec.Options["segment_id"]; written != nil {
		text, _ := written.(string)
		id, valid := clock.ParseID(trimmed(text))
		if !valid {
			check(problems, "segment_id", "must be a UUID")
		}
		schedule.SegmentID = id
	}
	return schedule
}

func tooFrequent(cron *jobs.Cron) bool {
	previous, found := cron.Next(clock.Now())
	for range checkedOccurrences {
		if !found {
			return false
		}
		var next time.Time
		if next, found = cron.Next(previous); found && next.Sub(previous) < ShortestCadence*time.Minute {
			return true
		}
		previous = next
	}
	return false
}

func PlanProblems(spec *automation.TriggerSpec, set *fields.Set) (problems fault.Problems) {
	plan, problems, _ := ParsePlan(spec)
	if len(problems) > 0 || plan == nil || plan.Due == nil {
		return problems
	}
	option := "mode"
	if spec.Type == DateRelative {
		option = "field"
	}
	switch known := set.Active(plan.Due.Field); {
	case known != nil && !isDate(known.Type):
		check(&problems, option, "must be a date or date and time field")
	case known != nil && plan.Due.At != nil && known.Type != "date":
		check(&problems, "at", "can only be used with date fields")
	case known == nil && spec.Type == DateRelative:
		check(&problems, option, "is not a field of this record type")
	case known == nil:
		check(&problems, option, fmt.Sprintf("is not available for this record type (it needs the field %s)", plan.Due.Field))
	}
	return problems
}

func InSegment(id string) *query.Filter {
	return query.Where(savedFilterField, query.InSavedFilter, id)
}

func ScheduleFilter(schedule *automation.Schedule) *query.Filter {
	if schedule.SegmentID == "" {
		return schedule.Filter
	}
	within := InSegment(schedule.SegmentID)
	if schedule.Filter == nil {
		return within
	}
	return query.And(*schedule.Filter, *within)
}

func LatestOccurrence(schedule *automation.Schedule, after, now time.Time, zone *time.Location) *time.Time {
	cron, err := jobs.ParseCron(schedule.Expression)
	if err != nil {
		return nil
	}
	var latest *time.Time
	at := after.In(zone)
	for {
		next, found := cron.Next(at)
		if !found || next.After(now) {
			return latest
		}
		moment := next.UTC()
		latest, at = &moment, next
	}
}
