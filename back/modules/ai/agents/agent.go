package agents

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/organization"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

const (
	use    access.Permission = "ai_agents.use"
	manage access.Permission = "ai_agents.manage"

	Reference = "ai_agents.agent"

	codeInvalid  = "ai_agents_invalid_agent"
	codeNoAgent  = "ai_agents_agent_not_found"
	codeChanged  = "ai_agents_agent_changed"
	usualSteps   = 6
	mostSteps    = 20
	longestName  = 120
	longestGuide = 4_000

	approveWrites   = "writes"
	approveExternal = "external"
)

var (
	chatTiers      = []string{string(ai.Fast), string(ai.Strong), string(ai.LongContext)}
	approvalScopes = []string{approveWrites, approveExternal}
)

type Agent struct {
	ID               string   `db:"id,key" json:"id"`
	Name             string   `db:"name" json:"name"`
	Type             string   `db:"record_type" json:"record_type"`
	Label            string   `json:"record_label"`
	Instructions     *string  `db:"instructions" json:"instructions"`
	Conditions       any      `db:"conditions" json:"conditions"`
	Tools            []string `db:"tools" json:"tools"`
	Success          any      `db:"success_conditions" json:"success_conditions"`
	RequiresApproval bool     `db:"requires_approval" json:"requires_approval"`
	ApprovalScope    string   `db:"approval_scope" json:"approval_scope"`
	MaxSteps         int      `db:"max_steps" json:"max_steps"`
	Tier             string   `db:"tier" json:"tier"`
	Position         int32    `db:"position" json:"position"`
	Enabled          bool     `db:"enabled" json:"enabled"`
	Version          uint32   `db:"version" json:"version"`
}

type agentInput struct {
	_                payload.Strict
	Name             string   `json:"name"`
	Type             string   `json:"record_type"`
	Instructions     *string  `json:"instructions"`
	Conditions       any      `json:"conditions,default"`
	Tools            []string `json:"tools,default"`
	Success          any      `json:"success_conditions,default"`
	RequiresApproval bool     `json:"requires_approval,default"`
	ApprovalScope    string   `json:"approval_scope,default"`
	MaxSteps         uint32   `json:"max_steps,default"`
	Tier             string   `json:"tier"`
	Position         int32    `json:"position,default"`
	Enabled          bool     `json:"enabled"`
	Version          *uint32  `json:"version"`
}

func (i *agentInput) Defaults() {
	i.RequiresApproval, i.ApprovalScope, i.MaxSteps = true, approveWrites, usualSteps
}

func noAgent() error { return fault.New(fault.NotFound, codeNoAgent, "AI agent not found") }

func idOf(written string) (string, error) {
	if id, valid := clock.ParseID(written); valid {
		return id, nil
	}
	return "", noAgent()
}

func (a *Agent) tier() *ai.Tier {
	tier := ai.Strong
	if slices.Contains(chatTiers, a.Tier) {
		tier = ai.Tier(a.Tier)
	}
	return &tier
}

func filterOf(content any) *query.Filter {
	if content == nil {
		return nil
	}
	filter := &query.Filter{}
	if payload.Convert(content, filter) != nil {
		return nil
	}
	return filter
}

func (i *agentInput) build(id string, version uint32) *Agent {
	tools := slices.Compact(slices.Sorted(slices.Values(i.Tools)))
	if tools == nil {
		tools = []string{}
	}
	built := &Agent{
		ID: id, Name: strings.TrimSpace(i.Name), Type: i.Type, Conditions: i.Conditions, Tools: tools, Success: i.Success,
		RequiresApproval: i.RequiresApproval, ApprovalScope: i.ApprovalScope, MaxSteps: int(i.MaxSteps), Tier: i.Tier,
		Position: i.Position, Enabled: i.Enabled, Version: version,
	}
	if i.Instructions != nil {
		if guide := strings.TrimSpace(*i.Instructions); guide != "" {
			built.Instructions = &guide
		}
	}
	return built
}

func (i *agentInput) check(registry *record.Registry, tools ai.Toolbox) fault.Problems {
	var problems fault.Problems
	if name := strings.TrimSpace(i.Name); name == "" || len([]rune(name)) > longestName {
		problems.Check("name", fmt.Sprintf("write a name with up to %d characters", longestName))
	}
	if entity := registry.Find(i.Type); entity == nil || entity.Title == "" {
		problems.Check("record_type", "choose a record type the agent will help with")
	}
	if i.Instructions != nil && len([]rune(*i.Instructions)) > longestGuide {
		problems.Check("instructions", fmt.Sprintf("write at most %d characters", longestGuide))
	}
	if !slices.Contains(chatTiers, i.Tier) {
		problems.Check("tier", "use fast, strong or long_context")
	}
	for _, key := range i.Tools {
		if tools.Find(key) == nil {
			problems.Check("tools", key+" is not a tool the AI can use; pick one from the list")
			break
		}
	}
	for _, known := range []struct {
		field   string
		content any
	}{{"conditions", i.Conditions}, {"success_conditions", i.Success}} {
		if known.content != nil && filterOf(known.content) == nil {
			problems.Check(known.field, "the conditions could not be read; build them again in the editor")
		}
	}
	if !slices.Contains(approvalScopes, i.ApprovalScope) {
		problems.Check("approval_scope", "use writes or external")
	}
	if i.MaxSteps < 1 || i.MaxSteps > mostSteps {
		problems.Check("max_steps", fmt.Sprintf("use between 1 and %d steps", mostSteps))
	}
	return problems
}

func (i *agentInput) validate(ctx context.Context, id string) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	tools, err := ai.Tools(ctx)
	if err != nil {
		return err
	}
	problems := i.check(registry, tools)
	if !slices.ContainsFunc(problems, func(problem fault.Violation) bool { return problem.Field == "name" }) {
		taken, err := nameTaken(ctx, strings.TrimSpace(i.Name), id)
		if err != nil {
			return err
		}
		if taken {
			problems.Check("name", "another agent already uses this name")
		}
	}
	if len(problems) == 0 {
		return nil
	}
	refused := fault.Fields("invalid AI agent", problems...)
	refused.Code = codeInvalid
	return refused
}

func (a *Agent) snapshot() map[string]any {
	return map[string]any{
		"name": a.Name, "record_type": a.Type, "instructions": a.Instructions, "conditions": a.Conditions, "tools": a.Tools,
		"success_conditions": a.Success, "requires_approval": a.RequiresApproval, "approval_scope": a.ApprovalScope, "max_steps": a.MaxSteps,
		"tier": a.Tier, "position": a.Position, "enabled": a.Enabled,
	}
}

func announce(ctx context.Context, tx *database.Tx, event string, before, after *Agent) error {
	var changed change.Field
	var id string
	changed.Field = "agent"
	if before != nil {
		id, changed.Old = before.ID, before.snapshot()
	}
	if after != nil {
		id, changed.New = after.ID, after.snapshot()
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: Reference, ID: id}, Type: event, Payload: map[string]any{"agent_id": id}, Changes: []change.Field{changed},
	})
}

func createAgent(ctx context.Context, input *agentInput) (*Agent, error) {
	if err := input.validate(ctx, ""); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	created := input.build(clock.NewID(), 1)
	return created, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := keptAgents.Insert(ctx, tx, created); err != nil {
			return err
		}
		return announce(ctx, tx, "ai_agents.agent_created", nil, created)
	})
}

func existing(ctx context.Context, written string) (*Agent, error) {
	id, err := idOf(written)
	if err != nil {
		return nil, err
	}
	found, err := findAgent(ctx, id)
	if err == nil && found == nil {
		err = noAgent()
	}
	return found, err
}

func updateAgent(ctx context.Context, written string, input *agentInput) (*Agent, error) {
	before, err := existing(ctx, written)
	if err != nil {
		return nil, err
	}
	if err := input.validate(ctx, before.ID); err != nil {
		return nil, err
	}
	version := before.Version
	if input.Version != nil {
		version = *input.Version
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	updated := input.build(before.ID, version)
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := replaceAgent(ctx, tx, updated, "someone changed this agent in the meantime; reload it and try again"); err != nil {
			return err
		}
		return announce(ctx, tx, "ai_agents.agent_updated", before, updated)
	})
	updated.Version++
	return updated, err
}

func deleteAgent(ctx context.Context, written string) error {
	before, err := existing(ctx, written)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		removed, err := removeAgent(ctx, tx, before.ID)
		if err != nil {
			return err
		}
		if !removed {
			return noAgent()
		}
		return announce(ctx, tx, "ai_agents.agent_deleted", before, nil)
	})
}

func labelled(ctx context.Context, found ...*Agent) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return err
	}
	for _, agent := range found {
		agent.Label = agent.Type
		if entity := registry.Find(agent.Type); entity != nil {
			agent.Label = entity.Plural(profile.Locale)
		}
	}
	return nil
}
