package bots

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/agents"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/portable"
	"aphel/text"
)

const (
	sectionKey     = "bots"
	itemKind       = "bot"
	agentReference = "ai_agents.agent"
	mostInPackage  = 50
	anyAgent       = "00000000-0000-0000-0000-000000000000"

	codeNameTaken  = "bots_flow_name_taken"
	unknownAgent   = " is not an AI agent of the package or the organization"
	needsAgentKey  = "an option that talks with an agent needs the agent key"
	unreadableText = "the bot definition could not be read: "
)

type packageFlow struct {
	_          payload.Strict
	Key        string `json:"key"`
	Name       string `json:"name"`
	Position   int32  `json:"position,default"`
	Enabled    bool   `json:"enabled,default"`
	Definition any    `json:"definition"`
}

func (p *packageFlow) Defaults() { p.Enabled = true }

var section = &portable.Section[[]packageFlow]{Name: sectionKey, Place: 80, Read: exported, Check: checkPackage, Steps: steps}

func agentActions(content any) (found []map[string]any) {
	whole, _ := content.(map[string]any)
	menus, _ := whole["menus"].([]any)
	for _, known := range menus {
		fields, _ := known.(map[string]any)
		options, _ := fields["options"].([]any)
		for _, one := range options {
			fields, _ := one.(map[string]any)
			if action, ok := fields["action"].(map[string]any); ok && action["type"] == string(talksToAgent) {
				found = append(found, action)
			}
		}
	}
	return found
}

func (d *definition) portable(keys map[string]string) (any, error) {
	plain, err := portable.Plain(*d)
	for _, action := range agentActions(plain) {
		id, _ := action["agent_id"].(string)
		delete(action, "agent_id")
		if action["agent"] = nil; keys[id] != "" {
			action["agent"] = keys[id]
		}
	}
	return plain, err
}

func (p *packageFlow) read(agent func(key string) (id string, err error)) (definition, error) {
	var parsed definition
	content, err := portable.Plain(p.Definition)
	if err != nil {
		return parsed, err
	}
	for _, action := range agentActions(content) {
		key, named := action["agent"].(string)
		if !named {
			return parsed, fault.New(fault.Validation, "", needsAgentKey)
		}
		delete(action, "agent")
		if action["agent_id"], err = agent(key); err != nil {
			return parsed, err
		}
	}
	if err := payload.Convert(content, &parsed); err != nil {
		return parsed, fault.New(fault.Validation, "", unreadableText+err.Error())
	}
	return parsed.tidy(), nil
}

func (p *packageFlow) normal() (any, error) {
	parsed, err := p.read(func(string) (string, error) { return anyAgent, nil })
	if err != nil {
		return nil, err
	}
	tidied, err := parsed.portable(nil)
	original := agentActions(p.Definition)
	for index, action := range agentActions(tidied) {
		action["agent"] = original[index]["agent"]
	}
	return tidied, err
}

func properties(name string, position int32, enabled bool, content any) configuration.Snapshot {
	return configuration.Snapshot{{Name: "name", Value: name}, {Name: "position", Value: position}, {Name: "enabled", Value: enabled}, {Name: "definition", Value: content}}
}

func storedWithKeys(ctx context.Context) (stored []flow, keys []configuration.Keyed, agentKeys map[string]string, err error) {
	if stored, err = allFlows(ctx); err != nil {
		return nil, nil, nil, err
	}
	keys, err = portable.Keyed(ctx, flowKind, stored, func(known *flow) configuration.Named { return configuration.Named{ID: known.ID, Name: known.Name} })
	if err != nil {
		return nil, nil, nil, err
	}
	agentKeys, err = configuration.ReferenceKeys(ctx, agentReference)
	return stored, keys, agentKeys, err
}

func exported(ctx context.Context) (any, error) {
	stored, keys, agentKeys, err := storedWithKeys(ctx)
	if err != nil || len(stored) == 0 {
		return nil, err
	}
	written := make([]packageFlow, len(stored))
	for index := range stored {
		known := &stored[index]
		content, err := known.Definition.portable(agentKeys)
		if err != nil {
			return nil, err
		}
		written[index] = packageFlow{Key: keys[index].Key, Name: known.Name, Position: known.Position, Enabled: known.Enabled, Definition: content}
	}
	return written, nil
}

func checkPackage(ctx context.Context, whole *configuration.Package, content []packageFlow, issues *portable.Issues) error {
	if len(content) > mostInPackage {
		issues.Add("", "too_many_bots", fmt.Sprintf("a package can have at most %d bots", mostInPackage))
	}
	index, err := configuration.LoadIndex(ctx, agentReference)
	if err != nil {
		return err
	}
	known, err := index.With(ctx, whole)
	if err != nil {
		return err
	}
	_, talking, err := module.Provider[agents.Conversations](ctx)
	if err != nil {
		return err
	}
	keys, names := map[string]bool{}, map[string]bool{}
	for index := range content {
		entry, at := &content[index], strconv.Itoa(index)
		issues.Key(entry.Key, at+".key", keys)
		name := strings.TrimSpace(entry.Name)
		if folded := text.Fold(name); !written(name, longestName) {
			issues.Add(at+".name", "invalid_name", "write a name with up to 120 characters")
		} else if names[folded] {
			issues.Add(at+".name", "duplicated_name", "is declared more than once")
		} else {
			names[folded] = true
		}
		entry.check(at, talking, known, issues)
	}
	return nil
}

func (p *packageFlow) check(at string, talking bool, known *configuration.KnownKeys, issues *portable.Issues) {
	parsed, err := p.read(func(key string) (string, error) {
		if !talking {
			issues.Add(at+".definition", "unknown_agent", agentsOff)
		} else if !known.Holds(agentReference, key) {
			issues.Add(at+".definition", "unknown_agent", key+unknownAgent)
		}
		return anyAgent, nil
	})
	if err != nil {
		issues.Add(at+".definition", "invalid_bot", fault.From(err).Message)
		return
	}
	for _, problem := range parsed.check(func(string) string { return "" }) {
		issues.Add(at+"."+problem.Field, "invalid_bot", problem.Message)
	}
}

func steps(ctx context.Context, _ *configuration.Package, content []packageFlow, _ time.Time) ([]portable.Step, error) {
	stored, keys, agentKeys, err := storedWithKeys(ctx)
	if err != nil {
		return nil, err
	}
	planned := make([]portable.Step, len(content))
	for index := range content {
		entry := &content[index]
		var before *flow
		if place := slices.IndexFunc(keys, func(known configuration.Keyed) bool { return known.Key == entry.Key }); place >= 0 {
			before = &stored[place]
		}
		taken := slices.ContainsFunc(stored, func(known flow) bool {
			return (before == nil || known.ID != before.ID) && text.Fold(known.Name) == text.Fold(strings.TrimSpace(entry.Name))
		})
		if planned[index], err = entry.step(before, taken, agentKeys); err != nil {
			return nil, err
		}
	}
	return planned, nil
}

func (p *packageFlow) step(before *flow, taken bool, agentKeys map[string]string) (portable.Step, error) {
	built := flow{ID: clock.NewID(), Name: strings.TrimSpace(p.Name), ChannelIDs: []string{}, Position: p.Position, Enabled: p.Enabled, Version: 1}
	step := portable.Step{Item: configuration.NewItem(sectionKey, itemKind, p.Key, built.Name), Reference: flowKind}
	content, err := p.normal()
	if err != nil {
		return step, err
	}
	after := properties(built.Name, built.Position, built.Enabled, content)
	if before != nil {
		built.ID, built.ChannelIDs, built.Version = before.ID, before.ChannelIDs, before.Version
		content, err := before.Definition.portable(agentKeys)
		if err != nil {
			return step, err
		}
		changes := configuration.Diff(properties(before.Name, before.Position, before.Enabled, content), after)
		step.Item = step.Item.Compared(changes)
		if taken && before.Name != built.Name {
			step.Item = step.Item.Conflicting(changes, codeNameTaken, "another bot is already named "+built.Name, false)
		}
	} else if step.Item = step.Item.Created(after.New()); taken {
		step.Item = step.Item.Conflicting(after.New(), codeNameTaken, "another bot is already named "+built.Name, false)
	}
	step.ID = built.ID
	step.Write = func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
		return p.write(ctx, tx, run, &built, before == nil, agentKeys)
	}
	return step, nil
}

func (p *packageFlow) write(ctx context.Context, tx *database.Tx, run *configuration.Run, built *flow, created bool, agentKeys map[string]string) (err error) {
	built.Definition, err = p.read(func(key string) (string, error) {
		if id := run.Applied.Resolved(agentReference, key); id != "" {
			return id, nil
		}
		for id, known := range agentKeys {
			if known == key {
				return id, nil
			}
		}
		return "", fault.New(fault.Validation, "", key+unknownAgent)
	})
	if err != nil {
		return err
	}
	if created {
		return flows.Insert(ctx, tx, built)
	}
	saved, err := updateFlow(ctx, tx, built)
	if err == nil && !saved {
		err = fault.New(fault.Conflict, codeChanged, "someone changed this bot in the meantime; plan the package again")
	}
	return err
}
