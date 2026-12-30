package assignment

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/assignment"
	"aphel/contracts/automation"
	"aphel/contracts/configuration"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
	"aphel/tenant"
)

const (
	manage         = access.Permission(contract.Manage)
	ruleKind       = "assignment.assignment_rule"
	ruleEvent      = "assignment_rule."
	codeNotFound   = "assignment_rule_not_found"
	invalidRule    = "invalid lead distribution rule"
	outsider       = "is not a member of the organization"
	longestBase    = 60
	usualTurns     = 10
	mostSimulation = 50
)

type saveRequest struct {
	_           payload.Strict
	Key         *string                          `json:"key"`
	Name        *string                          `json:"name"`
	Description payload.Optional[string]         `json:"description"`
	RecordType  *string                          `json:"record_type"`
	Strategy    *Strategy                        `json:"strategy"`
	Active      *bool                            `json:"is_active"`
	Members     *[]memberRequest                 `json:"members"`
	Routing     payload.Optional[routingRequest] `json:"routing"`
}

type simulateRequest struct {
	_      payload.Strict
	Count  *uint64        `json:"count"`
	Values map[string]any `json:"values,default"`
}

type memberView struct {
	Member
	Name    *string `json:"name"`
	AwayNow bool    `json:"away_now"`
	Active  bool    `json:"active"`
}

type ruleView struct {
	*Rule
	Members   []memberView `json:"members"`
	CanManage bool         `json:"can_manage"`
}

func missing() error {
	return fault.New(fault.NotFound, codeNotFound, "lead distribution rule was not found")
}

func requireRead(ctx context.Context) error {
	scope, err := access.From(ctx)
	if err != nil || scope.Has(automation.Manage) {
		return err
	}
	return scope.Require(manage)
}

func find(ctx context.Context, written string) (*Rule, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missing()
	}
	found, err := ruleByID(ctx, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}

func shown(ctx context.Context, rules []*Rule, known map[string]person) ([]*ruleView, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if known == nil {
		var ids []string
		for _, rule := range rules {
			for _, member := range rule.Members {
				ids = append(ids, member.UserID)
			}
		}
		if known, err = peopleByID(ctx, ids); err != nil {
			return nil, err
		}
	}
	now, views := clock.Now(), make([]*ruleView, len(rules))
	for index, rule := range rules {
		view := &ruleView{Rule: rule, Members: make([]memberView, len(rule.Members)), CanManage: scope.Has(manage)}
		for place, member := range rule.Members {
			view.Members[place] = memberView{Member: member, AwayNow: member.awayAt(now)}
			if user, found := known[member.UserID]; found {
				view.Members[place].Name, view.Members[place].Active = &user.name, user.active
			}
		}
		views[index] = view
	}
	return views, nil
}

func shownOne(ctx context.Context, rule *Rule, known map[string]person) (*ruleView, error) {
	views, err := shown(ctx, []*Rule{rule}, known)
	if err != nil {
		return nil, err
	}
	return views[0], nil
}

func list(ctx context.Context, wanted *ruleQuery, page httpapi.Page) ([]*ruleView, int, error) {
	if err := requireRead(ctx); err != nil {
		return nil, 0, err
	}
	rules, total, err := pageOfRules(ctx, wanted, page)
	if err != nil {
		return nil, 0, err
	}
	views, err := shown(ctx, rules, nil)
	return views, total, err
}

func readable(ctx context.Context, id string) (*Rule, error) {
	if err := requireRead(ctx); err != nil {
		return nil, err
	}
	return find(ctx, id)
}

func get(ctx context.Context, id string) (*ruleView, error) {
	rule, err := readable(ctx, id)
	if err != nil {
		return nil, err
	}
	return shownOne(ctx, rule, nil)
}

func create(ctx context.Context, request *saveRequest) (*ruleView, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(manage); err != nil {
		return nil, err
	}
	var problems fault.Problems
	if trimmed(request.Name) == nil {
		problems.Check("name", required)
	}
	if trimmed(request.RecordType) == nil {
		problems.Check("record_type", required)
	}
	if request.Strategy == nil {
		problems.Check("strategy", required)
	}
	if err := problems.Failure(invalidRule); err != nil {
		return nil, err
	}
	now := clock.Moment{Time: clock.Now()}
	rule := &Rule{ID: clock.NewID(), Active: true, Members: []Member{}, CreatedBy: &scope.UserID, CreatedAt: now, UpdatedAt: now}
	known, err := request.apply(ctx, rule)
	if err != nil {
		return nil, err
	}
	if key := trimmed(request.Key); key != nil {
		rule.Key, err = *key, ensureKey(ctx, *key, "")
	} else {
		rule.Key, err = freeKey(ctx, rule.Name)
	}
	if err != nil {
		return nil, err
	}
	if err := save(ctx, "created", nil, rule, rule.insert); err != nil {
		return nil, err
	}
	return shownOne(ctx, rule, known)
}

func managed(ctx context.Context, id string) (*Rule, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	return find(ctx, id)
}

func update(ctx context.Context, id string, expected *time.Time, request *saveRequest) (*ruleView, error) {
	current, err := managed(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	next := *current
	known, err := request.apply(ctx, &next)
	if err != nil {
		return nil, err
	}
	if key := trimmed(request.Key); key != nil && *key != current.Key {
		if err := ensureKey(ctx, *key, current.ID); err != nil {
			return nil, err
		}
		next.Key = *key
	}
	next.UpdatedAt = clock.Moment{Time: clock.Now()}
	switch err := save(ctx, "updated", current, &next, next.update); {
	case err == errUnchanged:
		return shownOne(ctx, current, known)
	case err != nil:
		return nil, err
	}
	return shownOne(ctx, &next, known)
}

func remove(ctx context.Context, id string) error {
	current, err := managed(ctx, id)
	if err != nil {
		return err
	}
	return save(ctx, "deleted", current, nil, current.remove)
}

func simulate(ctx context.Context, id string, request *simulateRequest) (*simulation, error) {
	rule, err := readable(ctx, id)
	if err != nil {
		return nil, err
	}
	count := uint64(usualTurns)
	if request.Count != nil {
		count = *request.Count
	}
	if count < 1 || count > mostSimulation {
		return nil, fault.Field("invalid simulation", "count", fmt.Sprintf("must be between 1 and %d", mostSimulation))
	}
	return rule.simulate(ctx, request.Values, int(count), clock.Now())
}

var errUnchanged = errors.New("the assignment rule did not change")

func save(ctx context.Context, verb string, before, after *Rule, write func(context.Context, *database.Tx) error) error {
	var old, updated any
	subject := after
	if before != nil {
		old = before.audited()
	}
	if after != nil {
		updated = after.audited()
	} else {
		subject = before
	}
	changes, err := change.Between(old, updated)
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		return errUnchanged
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := write(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: ruleKind, ID: subject.ID}, Type: ruleEvent + verb, Changes: changes,
			Payload: map[string]any{"key": subject.Key, "name": subject.Name, "record_type": subject.RecordType, "strategy": subject.Strategy, "is_active": subject.Active},
		})
	})
}

func (r *saveRequest) apply(ctx context.Context, rule *Rule) (map[string]person, error) {
	var problems fault.Problems
	if r.Name != nil {
		rule.Name = strings.TrimSpace(*r.Name)
		if rule.Name == "" {
			problems.Check("name", required)
		} else if utf8.RuneCountInString(rule.Name) > longestName {
			problems.Check("name", fmt.Sprintf("must have at most %d characters", longestName))
		}
	}
	if r.Description.Set {
		rule.Description = trimmed(r.Description.Value)
		if rule.Description != nil && utf8.RuneCountInString(*rule.Description) > longestDescription {
			problems.Check("description", fmt.Sprintf("must have at most %d characters", longestDescription))
		}
	}
	if key := trimmed(r.Key); key != nil && !configuration.ValidKey(*key) {
		problems.Check("key", "must start with a lowercase letter and use only lowercase letters, digits and underscores")
	}
	if r.RecordType != nil {
		rule.RecordType = strings.TrimSpace(*r.RecordType)
	}
	if r.Strategy != nil {
		rule.Strategy = *r.Strategy
	}
	if r.Active != nil {
		rule.Active = *r.Active
	}
	if r.Members != nil {
		rule.Members = parseMembers(*r.Members, &problems)
	}
	if r.Routing.Set {
		rule.Routing = nil
		if r.Routing.Value != nil {
			rule.Routing = r.Routing.Value.parse(&problems)
		}
	}
	if err := rule.checkTarget(ctx, &problems); err != nil {
		return nil, err
	}
	if rule.needsMembers() && len(rule.Members) == 0 {
		problems.Check("members", "must have at least one member (or routes with fallback none)")
	}
	known, err := rule.checkReferences(ctx, &problems)
	if err != nil {
		return nil, err
	}
	return known, problems.Failure(invalidRule)
}

func owned(ctx context.Context, kind string) (*record.Entity, error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled || entity.OwnerColumn == "" {
		return nil, err
	}
	return entity, nil
}

func (r *Rule) checkTarget(ctx context.Context, problems *fault.Problems) error {
	entity, err := owned(ctx, r.RecordType)
	if err != nil {
		return err
	}
	if entity == nil {
		problems.Check("record_type", "this record type is unavailable")
		return nil
	}
	if r.Routing == nil {
		return nil
	}
	known, err := fields.All(ctx, entity)
	if err != nil {
		return err
	}
	routed := known.Active(r.Routing.Field)
	if routed == nil && r.Routing.Field != "" {
		problems.Check("routing.field", "is not a field of this record type")
	}
	if r.Routing.Fallback == toFieldTeam && (routed == nil || routed.Custom() || routed.Definition.Type != field.Team) {
		problems.Check("routing.fallback", "the members of the record's team can only be used when the routing field is a team")
	}
	return nil
}

func (r *Rule) checkReferences(ctx context.Context, problems *fault.Problems) (map[string]person, error) {
	known, err := peopleByID(ctx, r.users())
	if err != nil {
		return nil, err
	}
	for index, member := range r.Members {
		if _, found := known[member.UserID]; !found {
			problems.Check(fmt.Sprintf("members.%d.user_id", index), outsider)
		}
	}
	if known == nil {
		known = map[string]person{}
	}
	if r.Routing == nil {
		return known, nil
	}
	var teams []string
	for _, route := range r.Routing.Routes {
		if route.TeamID != nil {
			teams = append(teams, *route.TeamID)
		}
	}
	existing, err := teamNames(ctx, teams)
	if err != nil {
		return nil, err
	}
	for index, route := range r.Routing.Routes {
		path := fmt.Sprintf("routing.routes.%d.", index)
		if route.TeamID != nil {
			if _, found := existing[*route.TeamID]; !found {
				problems.Check(path+"team_id", "was not found")
			}
		}
		for place, user := range route.UserIDs {
			if _, found := known[user]; !found {
				problems.Check(fmt.Sprintf("%suser_ids.%d", path, place), outsider)
			}
		}
	}
	return known, nil
}

func ensureKey(ctx context.Context, key, except string) error {
	taken, err := keyTaken(ctx, key, except)
	if err == nil && taken {
		err = fault.New(fault.Conflict, "assignment_rule_key_taken", "another lead distribution rule already uses this key")
	}
	return err
}

func freeKey(ctx context.Context, name string) (string, error) {
	base := configuration.KeyFromName(name)
	base = base[:min(len(base), longestBase)]
	candidate := base
	for suffix := 2; ; suffix++ {
		taken, err := keyTaken(ctx, candidate, "")
		if err != nil || !taken {
			return candidate, err
		}
		candidate = fmt.Sprintf("%s_%d", base, suffix)
	}
}

type target struct {
	RecordType string       `json:"record_type"`
	Label      string       `json:"label"`
	Labels     field.Labels `json:"labels"`
}

func targets(ctx context.Context) ([]target, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	listed := []target{}
	for _, known := range registry.All() {
		entity, err := owned(ctx, known.Type)
		if err != nil {
			return nil, err
		}
		if entity == nil {
			continue
		}
		labels, _ := entity.Traits[record.PluralLabels].(field.Labels)
		if labels == nil {
			labels = field.Labels{}
		}
		listed = append(listed, target{entity.Type, entity.PluralLabels().Text(), labels})
	}
	return listed, nil
}
