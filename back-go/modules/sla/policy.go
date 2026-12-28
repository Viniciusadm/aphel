package sla

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/clock"
	contract "aphel/contracts/sla"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

const (
	invalidPolicy   = "invalid SLA policy"
	mostPolicies    = 200
	longestName     = 140
	mostRuleFields  = 20
	mostRuleValues  = 100
	longestTarget   = 525_600
	minutesProblem  = "must be between 1 minute and 1 year"
	levelsProblem   = "attention must be above 0 and below the critical level, which is at most 100"
	noTargetProblem = "add at least one target"
	kindProblem     = "must be a kind of record with stages"
)

type rules map[string][]string

type target struct {
	_        payload.Strict
	Metric   string `json:"metric"`
	Minutes  uint32 `json:"minutes"`
	Warning  uint8  `json:"warning_percent"`
	Critical uint8  `json:"critical_percent"`
}

func (t *target) wrongMinutes() bool { return t.Minutes == 0 || t.Minutes > longestTarget }

func (t *target) wrongLevels() bool {
	return t.Warning == 0 || t.Warning >= t.Critical || t.Critical > 100
}

type policy struct {
	ID         string       `json:"id" db:"id,key"`
	Name       string       `json:"name" db:"name,audit"`
	RecordType string       `json:"record_type" db:"record_type,audit"`
	Rules      rules        `json:"match_rules" db:"match_rules,audit"`
	Calendar   *string      `json:"calendar_id" db:"calendar_id,audit"`
	Paused     []string     `json:"paused_stage_ids" db:"paused_stage_ids,audit"`
	Targets    []target     `json:"targets" db:"targets,audit"`
	Position   int32        `json:"position" db:"position,audit"`
	Active     bool         `json:"is_active" db:"is_active,audit"`
	CreatedAt  clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt  clock.Moment `json:"updated_at" db:"updated_at"`
}

type saveRequest struct {
	_          payload.Strict
	Name       *string                  `json:"name"`
	RecordType *string                  `json:"record_type"`
	Rules      *rules                   `json:"match_rules"`
	Calendar   payload.Optional[string] `json:"calendar_id"`
	Paused     *[]string                `json:"paused_stage_ids"`
	Targets    *[]target                `json:"targets"`
	Position   *int32                   `json:"position"`
	Active     *bool                    `json:"is_active"`
}

func (p *policy) matches(values record.Values) bool {
	for name, accepted := range p.Rules {
		if len(accepted) == 0 {
			continue
		}
		if written, given := ruleText(workflow.ValueIn(values, name)); !given || !slices.Contains(accepted, written) {
			return false
		}
	}
	return true
}

func ruleText(value any) (string, bool) {
	switch value := value.(type) {
	case string:
		return value, true
	case nil, []any, map[string]any:
		return "", false
	default:
		written, err := json.Marshal(value)
		return string(written), err == nil
	}
}

func (p *policy) pausesOn(stage string) bool { return stage != "" && slices.Contains(p.Paused, stage) }

func tidyValues(values []string) []string {
	tidied := []string{}
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			tidied = append(tidied, value)
		}
	}
	slices.Sort(tidied)
	return slices.Compact(tidied)
}

func (r rules) tidy() rules {
	tidied := rules{}
	for name, values := range r {
		tidied[strings.TrimSpace(name)] = tidyValues(values)
	}
	return tidied
}

func (r rules) tooMany() bool {
	if len(r) > mostRuleFields {
		return true
	}
	for _, values := range r {
		if len(values) > mostRuleValues {
			return true
		}
	}
	return false
}

func parseID(written, path string) (string, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return "", fault.Field(invalidPolicy, path, "must be an id")
	}
	return id, nil
}

func set[T any](target, value *T) {
	if value != nil {
		*target = *value
	}
}

func (r *saveRequest) onto(p policy) (*policy, error) {
	set(&p.Name, r.Name)
	set(&p.RecordType, r.RecordType)
	p.Name, p.RecordType = strings.TrimSpace(p.Name), strings.TrimSpace(p.RecordType)
	if r.Rules != nil {
		p.Rules = r.Rules.tidy()
	}
	if r.Calendar.Set {
		p.Calendar = nil
		if written := r.Calendar.Value; written != nil && strings.TrimSpace(*written) != "" {
			id, err := parseID(*written, "calendar_id.0")
			if err != nil {
				return nil, err
			}
			p.Calendar = &id
		}
	}
	if r.Paused != nil {
		p.Paused = make([]string, len(*r.Paused))
		for index, written := range *r.Paused {
			id, err := parseID(written, fmt.Sprintf("paused_stage_ids.%d", index))
			if err != nil {
				return nil, err
			}
			p.Paused[index] = id
		}
	}
	set(&p.Targets, r.Targets)
	set(&p.Position, r.Position)
	set(&p.Active, r.Active)
	return &p, nil
}

func stagedEntity(registry *record.Registry, kind string) *record.Entity {
	entity := registry.Find(strings.TrimSpace(kind))
	if _, staged := workflow.MappingOf(entity); !staged {
		return nil
	}
	return entity
}

func (p *policy) validate(ctx context.Context) error {
	if err := record.CheckType(p.RecordType); err != nil {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	var problems fault.Problems
	refuse := func(refused bool, path, problem string) {
		if refused {
			problems.Check(path, problem)
		}
	}
	length := utf8.RuneCountInString(p.Name)
	refuse(length == 0 || length > longestName, "name", "must have between 1 and 140 characters")
	staged := stagedEntity(registry, p.RecordType) != nil
	refuse(!staged, "record_type", kindProblem)
	refuse(p.Rules.tooMany(), "match_rules", "too many fields or values")
	if entity := registry.Find(p.RecordType); entity != nil {
		unknown := false
		for name := range p.Rules {
			unknown = unknown || entity.Field(name) == nil
		}
		refuse(unknown, "match_rules", "every rule must name a field of the record")
	}
	refuse(len(p.Targets) == 0, "targets", noTargetProblem)
	seen := map[string]bool{}
	for index := range p.Targets {
		wanted, path := &p.Targets[index], fmt.Sprintf("targets.%d.", index)
		refuse(!slices.Contains(contract.Metrics, wanted.Metric) || seen[wanted.Metric], path+"metric", "unknown or repeated metric")
		refuse(wanted.wrongMinutes(), path+"minutes", minutesProblem)
		refuse(wanted.wrongLevels(), path+"warning_percent", levelsProblem)
		seen[wanted.Metric] = true
	}
	if staged {
		if err := p.checkStages(ctx, &problems); err != nil {
			return err
		}
	}
	return problems.Failure(invalidPolicy)
}

func (p *policy) checkStages(ctx context.Context, problems *fault.Problems) error {
	if len(p.Paused) == 0 {
		return nil
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return err
	}
	pipelines, err := catalog.Pipelines(ctx, p.RecordType)
	if err != nil {
		return err
	}
	ids := make([]string, len(pipelines))
	for index := range pipelines {
		ids[index] = pipelines[index].ID
	}
	stages, err := catalog.Stages(ctx, ids...)
	for index, paused := range p.Paused {
		if !slices.ContainsFunc(stages, func(known workflow.PipelineStage) bool { return known.ID == paused && known.Kind == workflow.Open }) {
			problems.Check(fmt.Sprintf("paused_stage_ids.%d", index), "must be an open stage of this kind of record")
		}
	}
	return err
}
