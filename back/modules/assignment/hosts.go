package assignment

import (
	"context"
	"time"

	"aphel/clock"
	contract "aphel/contracts/assignment"
	"aphel/database"
	"aphel/fault"
)

const (
	mostNames = 1000
	mostHosts = 200
)

type hosts struct{}

func (r *Rule) host() contract.HostRule {
	host := contract.HostRule{ID: r.ID, Name: r.Name, Active: r.Active, Members: make([]contract.HostMember, len(r.Members))}
	optional := func(moment *clock.Moment) *time.Time {
		if moment == nil {
			return nil
		}
		return &moment.Time
	}
	for index, member := range r.Members {
		host.Members[index] = contract.HostMember{UserID: member.UserID, Away: member.Away, AwayFrom: optional(member.AwayFrom), AwayUntil: optional(member.AwayUntil)}
	}
	return host
}

func (hosts) RuleNames(ctx context.Context, ids []string) (map[string]string, error) {
	if len(ids) > mostNames {
		return nil, fault.New(fault.Validation, "", "at most 1000 assignment rule labels may be requested")
	}
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	return ruleNames(ctx, ids)
}

func (hosts) FindRule(ctx context.Context, id string) (*contract.HostRule, error) {
	rule, err := ruleByID(ctx, id)
	if err != nil || rule == nil {
		return nil, err
	}
	return new(rule.host()), nil
}

func (hosts) ActiveRules(ctx context.Context) ([]contract.HostRule, error) {
	rules, err := activeRules(ctx, nil, mostHosts)
	listed := make([]contract.HostRule, len(rules))
	for index, rule := range rules {
		listed[index] = rule.host()
	}
	return listed, err
}

func (hosts) Pool(ctx context.Context, id string, at time.Time) (*contract.HostPool, error) {
	rule, err := ruleByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if rule == nil || !rule.Active {
		return &contract.HostPool{}, nil
	}
	resolved, err := rule.pool(ctx, nil, at)
	if err != nil {
		return nil, err
	}
	available := &contract.HostPool{Rule: new(rule.host()), Members: make([]contract.WeightedHost, len(resolved.members))}
	for index, member := range resolved.members {
		available.Members[index] = contract.WeightedHost{UserID: member.UserID, Weight: int(member.weight)}
	}
	return available, nil
}

func (hosts) Pick(ctx context.Context, tx *database.Tx, id string, options []contract.WeightedHost) (contract.HostPick, error) {
	rule, err := lockedRule(ctx, tx, id)
	if err != nil || rule == nil {
		return contract.HostPick{}, err
	}
	if !rule.Active || len(options) == 0 {
		return contract.HostPick{Tracked: true}, nil
	}
	members, users := make([]recipient, len(options)), make([]string, len(options))
	for index, option := range options {
		members[index], users[index] = recipient{UserID: option.UserID, weight: uint32(option.Weight)}, option.UserID
	}
	counters, err := countersIn(ctx, tx, id, users, " FOR UPDATE")
	if err != nil {
		return contract.HostPick{}, err
	}
	loads, err := rule.loads(ctx, users)
	if err != nil {
		return contract.HostPick{}, err
	}
	picked := &assigned{rule: rule, candidates: candidatesOf(members, counters, loads), source: fromBooking, at: clock.Now()}
	picked.user = users[pick(rule.Strategy, picked.candidates, rule.Sequence+1)]
	return contract.HostPick{Tracked: true, UserID: picked.user}, picked.insert(ctx, tx)
}
