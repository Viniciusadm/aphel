package teaching

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/aiknowledge"
	"aphel/module"
	"aphel/modules/ai/agents"
	"aphel/modules/ai/filling"
	"aphel/organization"
	"aphel/records"
	"aphel/text"
)

const (
	mostItems      = 300
	longestExample = 600
)

type itemAnswer struct {
	Kind      string       `json:"kind"`
	Origin    string       `json:"origin"`
	ID        string       `json:"id"`
	Title     string       `json:"title"`
	Text      string       `json:"text"`
	Scope     *string      `json:"scope"`
	UpdatedAt *clock.Exact `json:"updated_at"`
	Path      *string      `json:"path"`
}

type useAnswer struct {
	Kind       string      `json:"kind"`
	ID         string      `json:"id"`
	Title      string      `json:"title"`
	Path       *string     `json:"path"`
	Task       *string     `json:"task"`
	Times      int         `json:"times"`
	LastUsedAt clock.Exact `json:"last_used_at"`
}

func pointer(value string) *string { return &value }

var sources = []any{
	&aiknowledge.Source{Items: fieldInstructions}, &aiknowledge.Source{Items: agentInstructions}, &aiknowledge.Source{Items: approvedExamples},
}

func fieldInstructions(ctx context.Context, _ int) ([]aiknowledge.Item, error) {
	taught, err := filling.InstructionsOf(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]aiknowledge.Item, len(taught))
	for index := range taught {
		known := &taught[index]
		items[index] = aiknowledge.Item{
			Kind: aiknowledge.Rule, Origin: "field", ID: known.Type + "." + known.Field, Title: known.Label, Text: known.Text, Scope: &known.TypeLabel,
			Path: pointer("/integrations/ai?tab=classification"),
		}
	}
	return items, nil
}

func agentInstructions(ctx context.Context, _ int) ([]aiknowledge.Item, error) {
	known, err := agents.All(ctx)
	if err != nil {
		return nil, err
	}
	var items []aiknowledge.Item
	for index := range known {
		agent := &known[index]
		if trimmed(agent.Instructions) != "" {
			items = append(items, aiknowledge.Item{
				Kind: aiknowledge.Rule, Origin: "agent", ID: agent.ID, Title: agent.Name, Text: *agent.Instructions, Scope: &agent.Name,
				Path: pointer("/integrations/ai?tab=agents"),
			})
		}
	}
	return items, nil
}

func approvedExamples(ctx context.Context, limit int) ([]aiknowledge.Item, error) {
	examples, err := filling.ApprovedFor(ctx, limit)
	if err != nil {
		return nil, err
	}
	items := make([]aiknowledge.Item, len(examples))
	for index := range examples {
		example := &examples[index]
		items[index] = aiknowledge.Item{
			Kind: aiknowledge.Example, Origin: "example", ID: example.ID, Text: text.Truncate(strings.TrimSpace(example.Input), longestExample),
			UpdatedAt: &example.UpdatedAt.Time, Path: pointer("/ai-review?tab=corrections"),
		}
		if example.CorrectLabel != nil {
			items[index].Title = *example.CorrectLabel
		}
		if example.Note != nil {
			items[index].Text += "\n\n" + *example.Note
		}
	}
	return items, nil
}

func moment(at *time.Time) *clock.Exact {
	if at == nil {
		return nil
	}
	return clock.OptionalExact(at)
}

func listItems(ctx context.Context) ([]itemAnswer, error) {
	declared, err := module.Extensions[*aiknowledge.Source](ctx)
	if err != nil {
		return nil, err
	}
	answers := []itemAnswer{}
	for _, source := range declared {
		items, err := source.Items(ctx, mostItems)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			answers = append(answers, itemAnswer{item.Kind, item.Origin, item.ID, item.Title, item.Text, item.Scope, moment(item.UpdatedAt), item.Path})
		}
	}
	return answers, nil
}

func pathOf(kind, id string) *string {
	switch kind {
	case aiknowledge.Rule:
		return pointer("/ai-knowledge?rule=" + id)
	case aiknowledge.Procedure:
		return pointer("/knowledge/" + id)
	case aiknowledge.Service:
		return pointer("/settings/services")
	}
	return nil
}

func usedOn(ctx context.Context, kind, written string) ([]useAnswer, error) {
	subject, err := records.Accessible(ctx, kind, written, records.Reading)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	tasks, err := module.Extensions[ai.Task](ctx)
	if err != nil {
		return nil, err
	}
	answers, err := servedBy(ctx, subject.Type, subject.ID)
	if err != nil {
		return nil, err
	}
	uses, err := usesOf(ctx, subject)
	if err != nil {
		return nil, err
	}
	for index := range uses {
		use := &uses[index]
		if use.Kind == aiknowledge.Service {
			continue
		}
		answer := useAnswer{Kind: use.Kind, ID: use.ID, Title: use.Title, Path: pathOf(use.Kind, use.ID), Times: use.times, LastUsedAt: use.usedAt}
		if position := slices.IndexFunc(tasks, func(task ai.Task) bool { return task.Key == use.task }); position >= 0 {
			answer.Task = pointer(pick(profile.Locale, tasks[position].LabelPT, tasks[position].LabelEN))
		}
		answers = append(answers, answer)
	}
	return answers, nil
}

func servedBy(ctx context.Context, kind, id string) ([]useAnswer, error) {
	answers := []useAnswer{}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	scopes, err := module.Extensions[*aiknowledge.Scope](ctx)
	if err != nil || len(scopes) == 0 {
		return answers, err
	}
	values, err := records.Load(ctx, entity, id)
	if err != nil || values == nil {
		return answers, err
	}
	now := clock.ExactAt(clock.Now())
	for _, scope := range scopes {
		ids, err := scope.Of(ctx, kind, values)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			continue
		}
		targets, err := scope.Targets(ctx)
		if err != nil {
			return nil, err
		}
		for _, target := range targets {
			if slices.Contains(ids, target.ID) {
				answers = append(answers, useAnswer{Kind: scope.Kind, ID: target.ID, Title: target.Label, Path: pathOf(scope.Kind, target.ID), Times: 1, LastUsedAt: now})
			}
		}
	}
	return answers, nil
}
