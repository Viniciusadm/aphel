package sla

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/crud"
	"aphel/fault"
)

const (
	policyKind = "sla.policy"

	codeNotFound  = "sla_policy_not_found"
	codeNameTaken = "sla_policy_name_taken"
	codeTooMany   = "too_many_sla_policies"
)

var policies = &crud.Resource[policy]{
	Table: policyTable, Type: policyKind, Event: "sla_policy",
	Payload: func(p *policy) any { return map[string]string{"policy_id": p.ID} },
}

func list(ctx context.Context) ([]policy, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	found, err := selectPolicies(ctx, "ORDER BY record_type, position, name")
	return append([]policy{}, found...), err
}

func managed(ctx context.Context, written string) (*policy, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	missing := fault.New(fault.NotFound, codeNotFound, "SLA policy not found")
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missing
	}
	found, err := findPolicy(ctx, id)
	if err == nil && found == nil {
		err = missing
	}
	return found, err
}

func create(ctx context.Context, request *saveRequest) (*policy, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	known, err := countPolicies(ctx)
	if err != nil {
		return nil, err
	}
	if known >= mostPolicies {
		return nil, fault.New(fault.Validation, codeTooMany, fmt.Sprintf("at most %d SLA policies", mostPolicies))
	}
	created, err := prepare(ctx, request, policy{ID: clock.NewID(), Rules: rules{}, Paused: []string{}, Targets: []target{}, Active: true})
	if err != nil {
		return nil, err
	}
	return created, policies.Create(ctx, created)
}

func prepare(ctx context.Context, request *saveRequest, current policy) (*policy, error) {
	next, err := request.onto(current)
	if err != nil {
		return nil, err
	}
	if err := next.validate(ctx); err != nil {
		return nil, err
	}
	taken, err := nameTaken(ctx, next.Name, next.ID)
	if err == nil && taken {
		err = fault.New(fault.Conflict, codeNameTaken, "another SLA policy has this name")
	}
	return next, err
}

func update(ctx context.Context, id string, request *saveRequest, expected *time.Time) (*policy, error) {
	current, err := managed(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := policies.CheckVersion(expected, current); err != nil {
		return nil, err
	}
	next, err := prepare(ctx, request, *current)
	if err != nil {
		return nil, err
	}
	return next, policies.Update(ctx, current, next)
}

func remove(ctx context.Context, id string) error {
	current, err := managed(ctx, id)
	if err != nil {
		return err
	}
	return policies.Delete(ctx, current)
}
