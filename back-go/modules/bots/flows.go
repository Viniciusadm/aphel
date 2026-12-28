package bots

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/agents"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
)

const (
	flowKind = "bots.flow"

	flowCreated = "bots.flow_created"
	flowUpdated = "bots.flow_updated"
	flowDeleted = "bots.flow_deleted"

	codeInvalid  = "bots_invalid_flow"
	codeNotFound = "bots_flow_not_found"
	codeChanged  = "bots_flow_changed"
)

type flowRequest struct {
	_          payload.Strict
	Name       string     `json:"name"`
	ChannelIDs []string   `json:"channel_ids,default"`
	Definition definition `json:"definition"`
	Position   int32      `json:"position,default"`
	Enabled    bool       `json:"enabled"`
	Version    *uint32    `json:"version"`
}

func noFlow() error { return fault.New(fault.NotFound, codeNotFound, "bot flow not found") }

func agentProblems(ctx context.Context, content *definition) (func(id string) string, error) {
	if !content.usesAgents() {
		return nil, nil
	}
	service, found, err := module.Provider[agents.Conversations](ctx)
	if err != nil {
		return nil, err
	}
	if !found {
		return func(string) string { return agentsOff }, nil
	}
	known, err := service.Agents(ctx)
	if err != nil {
		return nil, err
	}
	listed := make(map[string]bool, len(known))
	for _, agent := range known {
		listed[agent.ID] = true
	}
	return func(id string) string {
		if listed[id] {
			return ""
		}
		return inactive
	}, nil
}

func (r *flowRequest) build(ctx context.Context, id string) (*flow, error) {
	var problems fault.Problems
	name := strings.TrimSpace(r.Name)
	if !written(name, longestName) {
		problems.Check("name", "write a name with up to 120 characters")
	} else if taken, err := nameTaken(ctx, name, id); err != nil {
		return nil, err
	} else if taken {
		problems.Check("name", repeatedName)
	}
	channels := []string{}
	for _, chosen := range r.ChannelIDs {
		if channel, valid := clock.ParseID(chosen); valid {
			channels = append(channels, channel)
		} else {
			problems.Check("channel_ids", "choose channels from the list")
		}
	}
	agent, err := agentProblems(ctx, &r.Definition)
	if err != nil {
		return nil, err
	}
	if problems = append(problems, r.Definition.check(agent)...); len(problems) > 0 {
		refused := fault.Fields("invalid bot", problems...)
		refused.Code = codeInvalid
		return nil, refused
	}
	return &flow{ID: id, Name: name, ChannelIDs: channels, Definition: r.Definition.tidy(), Position: r.Position, Enabled: r.Enabled, Version: 1}, nil
}

type flowShown struct {
	Name       string     `json:"name"`
	ChannelIDs []string   `json:"channel_ids"`
	Definition definition `json:"definition"`
	Position   int32      `json:"position"`
	Enabled    bool       `json:"enabled"`
}

func (f *flow) audited() any {
	if f == nil {
		return nil
	}
	return flowShown{f.Name, f.ChannelIDs, f.Definition, f.Position, f.Enabled}
}

func announce(ctx context.Context, tx *database.Tx, event, id string, before, after *flow) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: flowKind, ID: id}, Type: event, Payload: map[string]string{"flow_id": id},
		Changes: []change.Field{{Field: "flow", Old: before.audited(), New: after.audited()}},
	})
}

func list(ctx context.Context) ([]flow, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	known, err := allFlows(ctx)
	return append([]flow{}, known...), err
}

func create(ctx context.Context, request flowRequest) (*flow, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	built, err := request.build(ctx, clock.NewID())
	if err != nil {
		return nil, err
	}
	return built, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := flows.Insert(ctx, tx, built); err != nil {
			return err
		}
		return announce(ctx, tx, flowCreated, built.ID, nil, built)
	})
}

func current(ctx context.Context, wanted string) (*flow, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(wanted)
	if !valid {
		return nil, noFlow()
	}
	found, err := findFlow(ctx, id)
	if err == nil && found == nil {
		err = noFlow()
	}
	return found, err
}

func update(ctx context.Context, id string, request flowRequest) (*flow, error) {
	before, err := current(ctx, id)
	if err != nil {
		return nil, err
	}
	built, err := request.build(ctx, before.ID)
	if err != nil {
		return nil, err
	}
	if built.Version = before.Version; request.Version != nil {
		built.Version = *request.Version
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		saved, err := updateFlow(ctx, tx, built)
		if err != nil {
			return err
		}
		if !saved {
			return fault.New(fault.Conflict, codeChanged, "someone changed this bot in the meantime; reload it and try again")
		}
		return announce(ctx, tx, flowUpdated, built.ID, before, built)
	})
	built.Version++
	return built, err
}

func remove(ctx context.Context, id string) error {
	before, err := current(ctx, id)
	if err != nil {
		return err
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		found, err := deleteFlow(ctx, tx, before.ID)
		if err != nil {
			return err
		}
		if !found {
			return noFlow()
		}
		return announce(ctx, tx, flowDeleted, before.ID, before, nil)
	})
}
