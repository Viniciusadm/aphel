package automations

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/fields"
	"aphel/modules/automations/flow"
	"aphel/query"
	"aphel/record"
)

const (
	stageChanged    = "deal.stage_changed"
	pipelineChanged = "deal.pipeline_changed"
	dealType        = "deals.deal"
)

var dealEvents = []string{stageChanged, pipelineChanged, "deal.amount_changed", "deal.owner_changed", "deal.expected_close_date_changed"}

func objectSchema(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func onVerb(key, label, description, verb string) *automation.Trigger {
	return &automation.Trigger{
		Key: key, Label: label, Description: description, Supports: automation.Automatable,
		Listens: func(eventType string) bool { return strings.HasSuffix(eventType, "."+verb) },
		Candidates: func(ctx context.Context, event *change.Event) ([]automation.Candidate, error) {
			subject, err := automation.EventRecord(ctx, event, verb)
			if err != nil || subject == nil {
				return nil, err
			}
			return automation.Single(key, event, *subject), nil
		},
	}
}

func onUpdate() *automation.Trigger {
	updated := onVerb(automation.RecordUpdated, "Registro alterado",
		"Fields of a record changed; `fields` limits the trigger to changes in any of the listed fields", "updated")
	updated.Options = objectSchema(map[string]any{"fields": map[string]any{
		"type": "array", "items": map[string]any{"type": "string"}, "description": "Field keys; empty means any change",
	}})
	listens := updated.Listens
	updated.Listens = func(eventType string) bool { return listens(eventType) || slices.Contains(dealEvents, eventType) }
	updated.Candidates = updatedRecord
	updated.Accepts = func(spec *automation.TriggerSpec, candidate *automation.Candidate) bool {
		wanted := spec.Texts("fields")
		return len(wanted) == 0 || slices.ContainsFunc(wanted, func(field string) bool { return slices.Contains(candidate.Moment.Changed, field) })
	}
	updated.Check = func(spec *automation.TriggerSpec, set *fields.Set) (problems fault.Problems) {
		if written, given := spec.Options["fields"]; given {
			if _, isList := written.([]any); !isList {
				problems.Check("trigger.fields", "must be a list of field keys")
			}
		}
		for index, key := range spec.Texts("fields") {
			if set.Find(key) == nil {
				problems.Check(fmt.Sprintf("trigger.fields.%d", index), "is not a field of this record type")
			}
		}
		return problems
	}
	return updated
}

func updatedRecord(ctx context.Context, event *change.Event) ([]automation.Candidate, error) {
	subject := event.Record
	if !slices.Contains(dealEvents, event.Type) {
		found, err := automation.EventRecord(ctx, event, "updated")
		if err != nil {
			return nil, err
		}
		subject = found
	}
	if subject == nil {
		return nil, nil
	}
	candidates := automation.Single(automation.RecordUpdated, event, *subject)
	moment, read := &candidates[0].Moment, automation.Changes
	switch event.Type {
	case stageChanged:
		read = automation.StageChange
	case pipelineChanged:
		read = automation.PipelineChange
	}
	moment.Changed, moment.Previous = read(event.Payload)
	return candidates, nil
}

func overTime(key, label, description string, options any) *automation.Trigger {
	return &automation.Trigger{
		Key: key, Label: label, Description: description, Options: options, TimeBased: true, Supports: automation.Automatable, Check: flow.PlanProblems,
	}
}

func filled(path, field string) []automation.RecordFilter {
	if field == "" {
		return nil
	}
	return []automation.RecordFilter{{Path: path, Filter: query.Where(field, query.IsNotEmpty, nil)}}
}

func onDate() *automation.Trigger {
	trigger := overTime(flow.DateRelative, "Data de um campo",
		"Runs once per record and field value when the date of `field` plus `offset` (for example -3d for three days before) is reached; `at` (HH:MM, organization time zone) sets the time of day for date fields",
		objectSchema(map[string]any{
			"field":  map[string]any{"type": "string", "description": "Date or date and time field", "x-field-types": []string{"date", "datetime"}},
			"offset": map[string]any{"type": "string", "pattern": `^[+-]?\d+(m|h|d|w)$`, "default": "0d", "description": "Signed offset from the field value, such as -3d or +2h"},
			"at":     map[string]any{"type": "string", "pattern": `^\d{2}:\d{2}$`, "description": "Time of day for date fields (HH:MM)"},
		}, "field"))
	trigger.Filters = func(spec *automation.TriggerSpec) []automation.RecordFilter {
		return filled("trigger.field", spec.Text("field"))
	}
	return trigger
}

func onStop() *automation.Trigger {
	trigger := overTime(flow.RecordStale, "Registro parado",
		"Runs once per stop when a record goes `days` days without updates (`no_update`), without tasks (`no_activity`, deals) or in the same stage (`same_stage`, deals); a new stop only counts after the record changes again",
		objectSchema(map[string]any{
			"mode": map[string]any{"type": "string", "enum": []string{"no_update", "no_activity", flow.SameStage}},
			"days": map[string]any{"type": "integer", "minimum": 1, "maximum": flow.LongestStop},
		}, "mode", "days"))
	trigger.Check = func(spec *automation.TriggerSpec, set *fields.Set) (problems fault.Problems) {
		if spec.Text("mode") != flow.SameStage || set.Entity.Type == dealType {
			return flow.PlanProblems(spec, set)
		}
		problems.Check("trigger.mode", "same_stage can only be used on deals")
		_, others, _ := flow.ParsePlan(spec)
		for _, problem := range others {
			if problem.Field != "trigger.mode" {
				problems = append(problems, problem)
			}
		}
		return problems
	}
	trigger.Filters = func(spec *automation.TriggerSpec) []automation.RecordFilter {
		return filled("trigger.mode", flow.StopField(spec))
	}
	return trigger
}

func onSchedule() *automation.Trigger {
	trigger := overTime(flow.Scheduled, "Agendamento",
		"Runs on every occurrence of `cron` (seconds minutes hours day month weekday, organization time zone, at least 15 minutes apart) for each record that matches `filter` and the segment `segment_id`, once per record and occurrence",
		objectSchema(map[string]any{
			"cron":       map[string]any{"type": "string", "description": "Cron with seconds, such as 0 0 9 * * MON"},
			"filter":     map[string]any{"type": "object", "description": "Filter AST of the listings"},
			"segment_id": map[string]any{"type": "string", "format": "uuid"},
		}, "cron"))
	trigger.Check = func(spec *automation.TriggerSpec, _ *fields.Set) fault.Problems {
		_, problems, _ := flow.ParsePlan(spec)
		return problems
	}
	trigger.Filters = func(spec *automation.TriggerSpec) (filters []automation.RecordFilter) {
		if filter, err := query.ParseFilter(spec.Options["filter"]); spec.Options["filter"] != nil && err == nil {
			filters = append(filters, automation.RecordFilter{Path: "trigger.filter", Filter: filter})
		}
		if id, valid := clock.ParseID(spec.Text("segment_id")); valid {
			filters = append(filters, automation.RecordFilter{Path: "trigger.segment_id", Filter: flow.InSegment(id)})
		}
		return filters
	}
	return trigger
}

var ownTriggers = []any{
	onVerb(automation.RecordCreated, "Registro criado", "A record of the automation type was created", "created"),
	onUpdate(),
	onVerb(automation.RecordDeleted, "Registro excluído", "A record was deleted; the record itself is no longer available, only its id and the event payload", "deleted"),
	&automation.Trigger{
		Key: automation.Manual, Label: "Execução manual", Supports: automation.Automatable,
		Description: "Runs only when someone asks to run the automation on a record (`POST /automations/{id}/run`)",
	},
	onDate(), onStop(), onSchedule(),
}

func supported(supports func(*record.Entity) bool, entity *record.Entity) bool {
	return supports == nil || supports(entity)
}
