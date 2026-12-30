package agents

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/ai/references"
	"aphel/payload"
	"aphel/text"
)

const (
	sectionKey        = "ai_agents"
	agentItem         = "ai_agent"
	mostPackageAgents = 100
)

type packageAgent struct {
	_                payload.Strict
	Key              string   `json:"key"`
	Name             string   `json:"name"`
	Type             string   `json:"record_type"`
	Instructions     *string  `json:"instructions,omitempty"`
	Conditions       any      `json:"conditions,omitempty,default"`
	Tools            []string `json:"tools,default"`
	Success          any      `json:"success_conditions,omitempty,default"`
	RequiresApproval bool     `json:"requires_approval,default"`
	ApprovalScope    string   `json:"approval_scope,default"`
	MaxSteps         uint32   `json:"max_steps,default"`
	Tier             string   `json:"tier"`
	Position         int32    `json:"position,default"`
	Enabled          bool     `json:"enabled,default"`
}

func (a *packageAgent) Defaults() {
	a.RequiresApproval, a.ApprovalScope, a.MaxSteps, a.Enabled = true, approveWrites, usualSteps, true
}

func (a *packageAgent) input() *agentInput {
	return &agentInput{
		Name: a.Name, Type: a.Type, Instructions: a.Instructions, Conditions: a.Conditions, Tools: a.Tools, Success: a.Success,
		RequiresApproval: a.RequiresApproval, ApprovalScope: a.ApprovalScope, MaxSteps: a.MaxSteps, Tier: a.Tier, Position: a.Position, Enabled: a.Enabled,
	}
}

func (a *Agent) properties() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "approval_scope", Value: a.ApprovalScope}, {Name: "conditions", Value: a.Conditions}, {Name: "enabled", Value: a.Enabled},
		{Name: "instructions", Value: a.Instructions}, {Name: "max_steps", Value: a.MaxSteps}, {Name: "name", Value: a.Name},
		{Name: "position", Value: a.Position}, {Name: "record_type", Value: a.Type}, {Name: "requires_approval", Value: a.RequiresApproval},
		{Name: "success_conditions", Value: a.Success}, {Name: "tier", Value: a.Tier}, {Name: "tools", Value: a.Tools},
	}
}

type keyedAgent struct {
	Agent
	key string
}

func keyed(ctx context.Context) ([]keyedAgent, error) {
	known, err := All(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := keys.Keys(ctx, Reference)
	if err != nil {
		return nil, err
	}
	named := make([]configuration.Named, len(known))
	for index := range known {
		named[index] = configuration.Named{ID: known[index].ID, Name: known[index].Name}
	}
	found := make([]keyedAgent, len(known))
	for index, assigned := range configuration.AssignKeys(named, stored) {
		found[index] = keyedAgent{known[index], assigned.Key}
	}
	return found, nil
}

func agentKeys(ctx context.Context) (map[string]string, error) {
	known, err := keyed(ctx)
	if err != nil {
		return nil, err
	}
	keys := make(map[string]string, len(known))
	for _, agent := range known {
		keys[agent.ID] = agent.key
	}
	return keys, nil
}

func packageKeys(whole *configuration.Package) []string {
	written, issue := configuration.ParseSection[[]packageAgent](whole.Section(sectionKey))
	if issue != nil {
		return nil
	}
	keys := make([]string, len(written))
	for index := range written {
		keys[index] = written[index].Key
	}
	return keys
}

type referring struct {
	fields []references.Fields
	index  *configuration.Index
}

func referencesOf(ctx context.Context, agents []packageAgent) (*referring, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	found := &referring{fields: make([]references.Fields, len(agents))}
	var kinds []string
	for index := range agents {
		if found.fields[index], err = references.FieldsOf(ctx, registry, agents[index].Type); err != nil {
			return nil, err
		}
		for _, kind := range found.fields[index] {
			kinds = append(kinds, kind)
		}
	}
	found.index, err = configuration.LoadIndex(ctx, kinds...)
	return found, err
}

func (r *referring) rewrite(agents []packageAgent, translate references.Translate) {
	for index := range agents {
		agent := &agents[index]
		agent.Conditions = references.Rewrite(agent.Conditions, r.fields[index], translate)
		agent.Success = references.Rewrite(agent.Success, r.fields[index], translate)
	}
}

type section struct{}

func (section) Key() string { return sectionKey }

func (section) Order() int { return 60 }

func (section) Export(ctx context.Context) (any, error) {
	known, err := keyed(ctx)
	if err != nil || len(known) == 0 {
		return nil, err
	}
	agents := make([]packageAgent, len(known))
	for index := range known {
		agent := &known[index]
		agents[index] = packageAgent{
			Key: agent.key, Name: agent.Name, Type: agent.Type, Instructions: agent.Instructions, Conditions: agent.Conditions, Tools: agent.Tools,
			Success: agent.Success, RequiresApproval: agent.RequiresApproval, ApprovalScope: agent.ApprovalScope, MaxSteps: uint32(agent.MaxSteps),
			Tier: agent.Tier, Position: agent.Position, Enabled: agent.Enabled,
		}
	}
	found, err := referencesOf(ctx, agents)
	if err != nil {
		return nil, err
	}
	found.rewrite(agents, found.index.Key)
	return agents, nil
}

func (section) Prune(ctx context.Context, content any, _ configuration.UnavailableFields) (any, []string, error) {
	tools, err := ai.Tools(ctx)
	if err != nil {
		return nil, nil, err
	}
	kept, removed := pruneTools(content, tools)
	return kept, removed, nil
}

func pruneTools(content any, tools ai.Toolbox) (kept any, removed []string) {
	agents, _ := content.([]any)
	for _, item := range agents {
		agent, _ := item.(map[string]any)
		listed, isList := agent["tools"].([]any)
		if !isList {
			continue
		}
		key, _ := agent["key"].(string)
		agent["tools"] = slices.DeleteFunc(slices.Clone(listed), func(value any) bool {
			tool, isText := value.(string)
			if !isText || tools.Find(tool) != nil {
				return false
			}
			removed = append(removed, fmt.Sprintf("%s.%s.tools.%s", sectionKey, key, tool))
			return true
		})
	}
	return content, removed
}

func unknownReferences(ctx context.Context, whole *configuration.Package, agents []packageAgent) ([]configuration.Issue, error) {
	found, err := referencesOf(ctx, agents)
	if err != nil {
		return nil, err
	}
	declared := map[string]map[string]bool{}
	for _, fields := range found.fields {
		for _, kind := range fields {
			if declared[kind] != nil {
				continue
			}
			if declared[kind], err = configuration.PackageReferenceKeys(ctx, whole, kind); err != nil {
				return nil, err
			}
		}
	}
	var issues []configuration.Issue
	for index := range agents {
		check := func(kind, key string) string {
			if !references.IsID(key) && found.index.ID(kind, key) == "" && !declared[kind][key] {
				issues = append(issues, configuration.Issue{
					Path: strconv.Itoa(index) + ".conditions", Code: "unknown_reference", Message: key + " exists neither in the package nor in the organization",
				})
			}
			return ""
		}
		references.Rewrite(agents[index].Conditions, found.fields[index], check)
		references.Rewrite(agents[index].Success, found.fields[index], check)
	}
	return issues, nil
}

func (section) Validate(ctx context.Context, whole *configuration.Package, content any) ([]configuration.Issue, error) {
	written, issue := configuration.ParseSection[[]packageAgent](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	tools, err := ai.Tools(ctx)
	if err != nil {
		return nil, err
	}
	var issues []configuration.Issue
	if len(written) > mostPackageAgents {
		issues = append(issues, configuration.Issue{Code: "too_many_agents", Message: fmt.Sprintf("a package can have at most %d agents", mostPackageAgents)})
	}
	unknown, err := unknownReferences(ctx, whole, written)
	if err != nil {
		return nil, err
	}
	issues = append(issues, unknown...)
	keys, names := map[string]bool{}, map[string]bool{}
	for index := range written {
		entry, path := &written[index], strconv.Itoa(index)
		issues = append(issues, configuration.CheckKey(entry.Key, path+".key", keys)...)
		name := strings.ToLower(strings.TrimSpace(entry.Name))
		if names[name] {
			issues = append(issues, configuration.Issue{Path: path + ".name", Code: "duplicated_name", Message: "is declared more than once"})
		}
		names[name] = true
		for _, problem := range entry.input().check(registry, tools) {
			issues = append(issues, configuration.Issue{Path: path + "." + problem.Field, Code: "invalid_agent", Message: problem.Message})
		}
	}
	return issues, nil
}

type plannedAgent struct {
	item  configuration.Item
	agent *Agent
	isNew bool
	key   string
}

func reconcile(ctx context.Context, content any, applied *configuration.Applied) ([]plannedAgent, error) {
	written, issue := configuration.ParseSection[[]packageAgent](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	found, err := referencesOf(ctx, written)
	if err != nil {
		return nil, err
	}
	found.rewrite(written, func(kind, key string) string {
		if references.IsID(key) {
			return ""
		}
		if applied != nil && applied.Resolved(kind, key) != "" {
			return applied.Resolved(kind, key)
		}
		return found.index.ID(kind, key)
	})
	known, err := keyed(ctx)
	if err != nil {
		return nil, err
	}
	planned := make([]plannedAgent, len(written))
	for index := range written {
		planned[index] = planOf(&written[index], known)
	}
	return planned, nil
}

func planOf(entry *packageAgent, known []keyedAgent) plannedAgent {
	name := strings.TrimSpace(entry.Name)
	taken := slices.ContainsFunc(known, func(agent keyedAgent) bool { return agent.key != entry.Key && text.Fold(agent.Name) == text.Fold(name) })
	item := configuration.NewItem(sectionKey, agentItem, entry.Key, name)
	conflicting := func(changes []configuration.Change) configuration.Item {
		return item.Conflicting(changes, "ai_agent_name_taken", "another agent is already named "+name, false)
	}
	position := slices.IndexFunc(known, func(agent keyedAgent) bool { return agent.key == entry.Key })
	if position < 0 {
		agent := entry.input().build(clock.NewID(), 1)
		if changes := agent.properties().New(); taken {
			item = conflicting(changes)
		} else {
			item = item.Created(changes)
		}
		return plannedAgent{item, agent, true, entry.Key}
	}
	current := &known[position].Agent
	agent := entry.input().build(current.ID, current.Version)
	if changes := configuration.Diff(current.properties(), agent.properties()); taken && text.Fold(current.Name) != text.Fold(name) {
		item = conflicting(changes)
	} else {
		item = item.Compared(changes)
	}
	return plannedAgent{item, agent, false, entry.Key}
}

func (section) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	planned, err := reconcile(ctx, content, nil)
	return configuration.ItemsOf(planned, func(plan *plannedAgent) configuration.Item { return plan.item }), err
}

func (section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	planned, err := reconcile(ctx, run.Content, run.Applied)
	if err != nil {
		return err
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return err
	}
	for index := range planned {
		plan := &planned[index]
		executes := run.Decisions.Executes(&plan.item)
		switch {
		case !executes && plan.item.Action != configuration.Unchanged:
			continue
		case executes && plan.isNew:
			err = keptAgents.Insert(ctx, tx, plan.agent)
		case executes:
			err = replaceAgent(ctx, tx, plan.agent, "someone changed this agent in the meantime; plan the package again")
		}
		if err != nil {
			return err
		}
		if err := keys.Assign(ctx, tx, Reference, plan.agent.ID, plan.key); err != nil {
			return err
		}
		run.Applied.Resolve(Reference, plan.key, plan.agent.ID)
	}
	return nil
}
