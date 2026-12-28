package teaching

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"aphel/access"
	"aphel/contracts/ai"
	"aphel/contracts/aifields"
	"aphel/contracts/aiknowledge"
	"aphel/module"
	"aphel/modules/ai/filling"
	"aphel/payload"
)

const (
	longestMessage = 8_000
	mostFound      = 3
)

type trialInput struct {
	_    payload.Strict
	Text string `json:"text"`
	Type string `json:"record_type"`
}

type trialRule struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	ScopeLabel string `json:"scope_label"`
}

type trialItem struct {
	Kind  string  `json:"kind"`
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Text  string  `json:"text"`
	Path  *string `json:"path"`
}

type trial struct {
	Decisions []filling.Preview `json:"decisions"`
	Rules     []trialRule       `json:"rules"`
	Found     []trialItem       `json:"found"`
}

func try(ctx context.Context, input trialInput) (*trial, error) {
	message := strings.TrimSpace(input.Text)
	if message == "" || len([]rune(message)) > longestMessage {
		return nil, invalid("invalid message", "text", fmt.Sprintf("write between 1 and %d characters", longestMessage))
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(input.Type)
	if err != nil {
		return nil, err
	}
	if err := access.Require(ctx, entity.Read); err != nil {
		return nil, err
	}
	made := &trial{Rules: []trialRule{}}
	if made.Rules, err = rulesTried(ctx, input.Type); err != nil {
		return nil, err
	}
	if made.Found, err = itemsFound(ctx, message); err != nil {
		return nil, err
	}
	made.Decisions, err = filling.PreviewOf(ctx, input.Type, message)
	return made, err
}

func rulesTried(ctx context.Context, kind string) ([]trialRule, error) {
	places, err := knownPlaces(ctx)
	if err != nil {
		return nil, err
	}
	task, err := aifields.TaskOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	rules, err := rulesFor(ctx, &ai.Options{Task: task})
	if err != nil {
		return nil, err
	}
	tried := make([]trialRule, len(rules))
	for index := range rules {
		tried[index] = trialRule{rules[index].ID, rules[index].Text, places.label(&rules[index])}
	}
	return tried, nil
}

func itemsFound(ctx context.Context, message string) ([]trialItem, error) {
	sources, err := module.Extensions[*aiknowledge.Source](ctx)
	if err != nil {
		return nil, err
	}
	found := []trialItem{}
	for _, source := range sources {
		if source.ForMessage == nil {
			continue
		}
		items, err := source.ForMessage(ctx, message, mostFound)
		if err != nil {
			slog.WarnContext(ctx, "a knowledge source could not be searched", "error", err)
			continue
		}
		for _, item := range items {
			found = append(found, trialItem{item.Kind, item.ID, item.Title, item.Text, item.Path})
		}
	}
	return found, nil
}
