package sla

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/services"
	contract "aphel/contracts/sla"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/payload"
	"aphel/portable"
	"aphel/record"
	"aphel/text"
)

const (
	sectionKey   = "sla_policies"
	sectionItem  = "sla_policy"
	calendarKind = "business_calendar.calendar"
	calendars    = "business_calendar"
	teamKind     = "teams.team"
)

var portableKinds = []string{services.Type, calendarKind, workflow.Pipelines, workflow.Stages, teamKind}

type packagePolicy struct {
	_          payload.Strict
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	RecordType string   `json:"record_type"`
	Rules      rules    `json:"match_rules,default,omitempty"`
	Calendar   *string  `json:"calendar,omitempty"`
	Paused     []string `json:"paused_stages,default,omitempty"`
	Targets    []target `json:"targets"`
	Position   int32    `json:"position,default"`
	Active     bool     `json:"active,default"`
}

func (p *packagePolicy) Defaults() { p.Active = true }

func (p *packagePolicy) calendar() string { return strings.TrimSpace(textOf(p.Calendar)) }

type policiesSection struct {
	portable.Section[[]packagePolicy]
}

var section = &policiesSection{portable.Section[[]packagePolicy]{Name: sectionKey, Place: 30, Read: export, Check: check, Steps: steps}}

func (s *policiesSection) Prune(ctx context.Context, content any, _ configuration.UnavailableFields) (any, []string, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, nil, err
	}
	written, listed := content.([]any)
	if state.Enabled(calendars) || !listed {
		return content, nil, nil
	}
	var removed []string
	for _, entry := range written {
		values, _ := entry.(map[string]any)
		key, _ := values["key"].(string)
		if calendar, _ := values["calendar"].(string); strings.TrimSpace(calendar) != "" {
			removed = append(removed, sectionKey+"."+key+".calendar."+calendar)
			values["calendar"] = nil
		}
	}
	return content, removed, nil
}

func ruleKind(entity *record.Entity, name string) string {
	if entity == nil {
		return ""
	}
	known := entity.Field(name)
	switch {
	case known == nil:
	case known.Type == field.Team:
		return teamKind
	case known.Type == field.Record && slices.Contains(portableKinds, known.Config.Target):
		return known.Config.Target
	}
	return ""
}

func keyed(ctx context.Context) ([]policy, []configuration.Keyed, error) {
	stored, err := selectPolicies(ctx, "ORDER BY created_at, id")
	if err != nil {
		return nil, nil, err
	}
	keys, err := portable.Keyed(ctx, policyKind, stored, func(known *policy) configuration.Named { return configuration.Named{ID: known.ID, Name: known.Name} })
	return stored, keys, err
}

func (p *policy) portable(entity *record.Entity, index *configuration.Index) packagePolicy {
	written := packagePolicy{Name: p.Name, RecordType: p.RecordType, Rules: rules{}, Paused: []string{}, Targets: p.Targets, Position: p.Position, Active: p.Active}
	for name, values := range p.Rules {
		if kind := ruleKind(entity, name); kind != "" {
			values = translated(values, func(id string) string { return index.KeyOr(kind, id) })
		}
		written.Rules[name] = values
	}
	if p.Calendar != nil {
		key := index.KeyOr(calendarKind, *p.Calendar)
		written.Calendar = &key
	}
	written.Paused = translated(p.Paused, func(id string) string { return index.KeyOr(workflow.Stages, id) })
	return written
}

func translated(values []string, translate func(string) string) []string {
	changed := make([]string, len(values))
	for index, value := range values {
		changed[index] = translate(value)
	}
	return tidyValues(changed)
}

func export(ctx context.Context) (any, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	index, err := configuration.LoadIndex(ctx, portableKinds...)
	if err != nil {
		return nil, err
	}
	stored, keys, err := keyed(ctx)
	exported := make([]packagePolicy, len(stored))
	for place := range stored {
		exported[place] = stored[place].portable(registry.Find(stored[place].RecordType), index)
		exported[place].Key = keys[place].Key
	}
	return exported, err
}

func check(ctx context.Context, whole *configuration.Package, entries []packagePolicy, issues *portable.Issues) error {
	_, stored, err := keyed(ctx)
	if err != nil {
		return err
	}
	total := len(stored)
	for index := range entries {
		if !slices.ContainsFunc(stored, func(known configuration.Keyed) bool { return known.Key == entries[index].Key }) {
			total++
		}
	}
	if total > mostPolicies {
		issues.Add("", codeTooMany, fmt.Sprintf("an organization can have at most %d SLA policies", mostPolicies))
	}
	index, err := configuration.LoadIndex(ctx, portableKinds...)
	if err != nil {
		return err
	}
	known, err := index.With(ctx, whole)
	if err != nil {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	keys, names := map[string]bool{}, map[string]bool{}
	for place := range entries {
		entry, at := &entries[place], strconv.Itoa(place)
		issues.Key(entry.Key, at+".key", keys)
		issues.Name(entry.Name, at+".name", longestName, names)
		*issues = append(*issues, configuration.Under(at, entry.issues(stagedEntity(registry, entry.RecordType), known))...)
	}
	return nil
}

func (p *packagePolicy) issues(entity *record.Entity, known *configuration.KnownKeys) []configuration.Issue {
	var issues portable.Issues
	if entity == nil {
		issues.Add("record_type", "invalid_record_type", kindProblem)
	}
	if p.Rules.tooMany() {
		issues.Add("match_rules", "too_many_rules", fmt.Sprintf("at most %d fields with %d values each", mostRuleFields, mostRuleValues))
	}
	if entity != nil {
		p.Rules.tidy().issues(entity, known, &issues)
	}
	if calendar := p.calendar(); calendar != "" && !known.Holds(calendarKind, calendar) {
		issues.Add("calendar", "unknown_calendar", "must be the key of a business calendar in the package or in the organization")
	}
	for index, stage := range p.Paused {
		if !known.Holds(workflow.Stages, strings.TrimSpace(stage)) {
			issues.Add(fmt.Sprintf("paused_stages.%d", index), "unknown_stage", "must be a pipeline/stage key in the package or in the organization")
		}
	}
	if len(p.Targets) == 0 {
		issues.Add("targets", "missing_targets", noTargetProblem)
	}
	seen := map[string]bool{}
	for index := range p.Targets {
		wanted, at := &p.Targets[index], fmt.Sprintf("targets.%d.", index)
		metric := strings.TrimSpace(wanted.Metric)
		if !slices.Contains(contract.Metrics, metric) || seen[metric] {
			issues.Add(at+"metric", "invalid_metric", fmt.Sprintf("must be one of %s and appear once", strings.Join(contract.Metrics, ", ")))
		}
		seen[metric] = true
		if wanted.wrongMinutes() {
			issues.Add(at+"minutes", "invalid_minutes", minutesProblem)
		}
		if wanted.wrongLevels() {
			issues.Add(at+"warning_percent", "invalid_levels", levelsProblem)
		}
	}
	return issues
}

func (r rules) issues(entity *record.Entity, known *configuration.KnownKeys, issues *portable.Issues) {
	for _, name := range r.names() {
		if entity.Field(name) == nil {
			issues.Add("match_rules."+name, "unknown_field", "must be a field of the record")
			continue
		}
		kind := ruleKind(entity, name)
		for _, value := range r[name] {
			if kind != "" && !known.Holds(kind, value) {
				issues.Add("match_rules."+name, "unknown_reference", fmt.Sprintf("%s is not the key of a %s in the package or in the organization", value, kind))
			}
		}
	}
}

func (r rules) names() []string {
	names := make([]string, 0, len(r))
	for name := range r {
		names = append(names, name)
	}
	slices.SortFunc(names, cmp.Compare[string])
	return names
}

func (p *packagePolicy) snapshot() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "name", Value: p.Name}, {Name: "record_type", Value: p.RecordType}, {Name: "match_rules", Value: p.Rules}, {Name: "calendar", Value: p.Calendar},
		{Name: "paused_stages", Value: p.Paused}, {Name: "targets", Value: p.Targets}, {Name: "position", Value: p.Position}, {Name: "active", Value: p.Active},
	}
}

func (p packagePolicy) tidy() packagePolicy {
	p.Name, p.RecordType, p.Rules, p.Paused = strings.TrimSpace(p.Name), strings.TrimSpace(p.RecordType), p.Rules.tidy(), tidyValues(p.Paused)
	calendar := p.calendar()
	if p.Calendar = nil; calendar != "" {
		p.Calendar = &calendar
	}
	p.Targets = append([]target{}, p.Targets...)
	for index := range p.Targets {
		p.Targets[index].Metric = strings.TrimSpace(p.Targets[index].Metric)
	}
	return p
}

func steps(ctx context.Context, _ *configuration.Package, entries []packagePolicy, at time.Time) ([]portable.Step, error) {
	stored, keys, err := keyed(ctx)
	if err != nil {
		return nil, err
	}
	index, err := configuration.LoadIndex(ctx, portableKinds...)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	planned := make([]portable.Step, len(entries))
	for place := range entries {
		entry := entries[place].tidy()
		entity := registry.Find(entry.RecordType)
		proposed := policy{ID: clock.NewID(), CreatedAt: clock.Moment{Time: at}}
		changes, renamed := entry.snapshot().New(), true
		position := slices.IndexFunc(keys, func(known configuration.Keyed) bool { return known.Key == entry.Key })
		if position >= 0 {
			current := &stored[position]
			proposed, renamed = *current, current.Name != entry.Name
			before := current.portable(registry.Find(current.RecordType), index)
			changes = configuration.Diff(before.snapshot(), entry.snapshot())
		}
		taken := renamed && slices.ContainsFunc(stored, func(known policy) bool {
			return known.ID != proposed.ID && text.Fold(known.Name) == text.Fold(entry.Name)
		})
		item := configuration.NewItem(sectionKey, sectionItem, entry.Key, entry.Name)
		switch {
		case taken:
			item = item.Conflicting(changes, codeNameTaken, "the organization already has another SLA policy named "+entry.Name, false)
		case position < 0:
			item = item.Created(changes)
		default:
			item = item.Compared(changes)
		}
		proposed.UpdatedAt.Time = at
		planned[place] = portable.Step{Item: item, Reference: policyKind, ID: proposed.ID, Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
			if err := entry.resolve(&proposed, entity, index, run); err != nil {
				return err
			}
			if position < 0 {
				return policyTable.Insert(ctx, tx, &proposed)
			}
			return policyTable.Update(ctx, tx, &proposed)
		}}
	}
	return planned, nil
}

func (p *packagePolicy) resolve(onto *policy, entity *record.Entity, index *configuration.Index, run *configuration.Run) error {
	var missing error
	lookup := func(kind string) func(string) string {
		return func(key string) string {
			id := index.Resolve(run, kind, key)
			if id == "" && missing == nil {
				missing = fault.Newf(fault.Validation, "", "the SLA policy %s references %s %s, which was not applied", p.Key, kind, key)
			}
			return id
		}
	}
	onto.Name, onto.RecordType, onto.Targets, onto.Position, onto.Active = p.Name, p.RecordType, p.Targets, p.Position, p.Active
	onto.Rules, onto.Calendar, onto.Paused = rules{}, nil, []string{}
	for _, name := range p.Rules.names() {
		values := p.Rules[name]
		if kind := ruleKind(entity, name); kind != "" {
			values = mapped(values, lookup(kind))
		}
		onto.Rules[name] = values
	}
	if p.Calendar != nil {
		id := lookup(calendarKind)(*p.Calendar)
		onto.Calendar = &id
	}
	onto.Paused = mapped(p.Paused, lookup(workflow.Stages))
	return missing
}

func mapped(values []string, translate func(string) string) []string {
	changed := make([]string, len(values))
	for index, value := range values {
		changed[index] = translate(value)
	}
	return changed
}

var references = portable.References(policyKind, sectionKey, func(entry *packagePolicy) string { return entry.Key }, keyed)
