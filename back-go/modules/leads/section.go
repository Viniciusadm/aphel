package leads

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/choices"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/payload"
	"aphel/portable"
)

const sectionKey = "lifecycle"

type packageTransition struct {
	_         payload.Strict
	Trigger   string   `json:"trigger"`
	Enabled   bool     `json:"enabled"`
	Target    string   `json:"target_stage"`
	From      []string `json:"from_stages,default"`
	FromEmpty bool     `json:"from_empty,default"`
}

type packageLifecycle struct {
	_            payload.Strict
	Reasons      []choices.Entry     `json:"disqualification_reasons,default"`
	Transitions  []packageTransition `json:"transitions,default"`
	Disqualified *string             `json:"disqualified_stage"`
}

var section = &portable.Section[packageLifecycle]{Name: sectionKey, Place: 180, Read: exported, Check: checkPackage, Steps: steps}

func exported(ctx context.Context) (any, error) {
	known, err := reasons.Entries(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := readSettings(ctx)
	if err != nil {
		return nil, err
	}
	written := &packageLifecycle{Reasons: known, Transitions: make([]packageTransition, len(settings.Rules)), Disqualified: settings.Disqualified}
	for index, rule := range settings.Rules {
		written.Transitions[index] = packageTransition{Trigger: string(rule.Trigger), Enabled: rule.Enabled, Target: rule.Target, From: rule.From, FromEmpty: rule.FromEmpty}
	}
	return written, nil
}

func checkPackage(_ context.Context, _ *configuration.Package, content packageLifecycle, issues *portable.Issues) error {
	reasons.Check(content.Reasons, "disqualification_reasons", issues)
	usual, seen := settingsFrom(nil), map[string]bool{}
	for index, transition := range content.Transitions {
		path := fmt.Sprintf("transitions.%d", index)
		if usual.rule(Trigger(transition.Trigger)) == nil {
			issues.Add(path+".trigger", "invalid_trigger", triggerProblem)
		} else if seen[transition.Trigger] {
			issues.Add(path+".trigger", "duplicated_trigger", "is declared more than once")
		}
		seen[transition.Trigger] = true
		for _, stage := range append([]string{transition.Target}, transition.From...) {
			if !validStage(stage) {
				issues.Add(path, "invalid_stage", fmt.Sprintf("stages must have between 1 and %d characters", longestStage))
				break
			}
		}
	}
	if stage := trimmed(content.Disqualified); stage != nil && utf8.RuneCountInString(*stage) > longestStage {
		issues.Add("disqualified_stage", "invalid_stage", fmt.Sprintf("must have at most %d characters", longestStage))
	}
	return nil
}

func steps(ctx context.Context, _ *configuration.Package, content packageLifecycle, at time.Time) ([]portable.Step, error) {
	planned, err := reasons.Steps(ctx, sectionKey, content.Reasons, at)
	if err != nil {
		return nil, err
	}
	settings, err := settingsStep(ctx, &content, at)
	if err != nil || settings == nil {
		return planned, err
	}
	return append(planned, *settings), nil
}

func (s *Settings) portable() configuration.Snapshot {
	var snapshot configuration.Snapshot
	for _, rule := range s.Rules {
		snapshot = append(snapshot, configuration.Property{Name: "transitions." + string(rule.Trigger), Value: map[string]any{
			"enabled": rule.Enabled, "target_stage": rule.Target, "from_stages": rule.From, "from_empty": rule.FromEmpty,
		}})
	}
	return append(snapshot, configuration.Property{Name: "disqualified_stage", Value: s.Disqualified})
}

func (l *packageLifecycle) over(current *Settings) *Settings {
	next := current.copied()
	for _, transition := range l.Transitions {
		rule := next.rule(Trigger(transition.Trigger))
		if rule == nil {
			continue
		}
		rule.Enabled, rule.Target, rule.FromEmpty, rule.From = transition.Enabled, strings.TrimSpace(transition.Target), transition.FromEmpty, []string{}
		for _, stage := range transition.From {
			rule.From = append(rule.From, strings.TrimSpace(stage))
		}
	}
	if l.Disqualified != nil {
		next.Disqualified = trimmed(l.Disqualified)
	}
	return next
}

func settingsStep(ctx context.Context, content *packageLifecycle, at time.Time) (*portable.Step, error) {
	if len(content.Transitions) == 0 && content.Disqualified == nil {
		return nil, nil
	}
	current, err := readSettings(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	next := content.over(current)
	item, changes := configuration.NewItem(sectionKey, "lifecycle_settings", "settings", "Ciclo de vida"), configuration.Diff(current.portable(), next.portable())
	if current.UpdatedAt == nil && len(changes) > 0 {
		item = item.Created(changes)
	} else {
		item = item.Compared(changes)
	}
	return &portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		return writeSettings(ctx, tx, next, scope.UserID, at)
	}}, nil
}
