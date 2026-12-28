package filling

import (
	"context"
	"strings"

	"aphel/contracts/aifields"
	"aphel/text"
)

type Preview struct {
	Field      string  `json:"field"`
	Label      string  `json:"label"`
	Value      *string `json:"value_label"`
	Confidence int     `json:"confidence"`
	Sure       bool    `json:"sure"`
	Rationale  *string `json:"rationale"`
}

func PreviewOf(ctx context.Context, kind, input string) ([]Preview, error) {
	shown := []Preview{}
	filling, rules, err := open(ctx, kind)
	if filling == nil || err != nil {
		return shown, err
	}
	if filling.targets, err = targetsOf(ctx, filling.set, rules, filling.locale); err != nil || filling.targets == nil {
		return shown, err
	}
	filling.input = text.Truncate(strings.TrimSpace(input), longestText)
	request, err := filling.request(similarExamples(ctx, kind, filling.targets, input))
	if err != nil {
		return nil, err
	}
	outcome, err := filling.ask(ctx, nil, request)
	if err != nil {
		return nil, err
	}
	answers := answersOf(outcome, filling.targets)
	for index := range filling.targets {
		known := &filling.targets[index]
		given, answered := answers[known.rule.Field]
		if !answered {
			continue
		}
		preview := Preview{Field: known.rule.Field, Label: known.label, Confidence: given.confidence, Rationale: given.rationale}
		if known.rule.Kind == aifields.Identify {
			identity, _ := given.value.(map[string]any)
			if written, textual := identity["value"].(string); textual {
				preview.Value = &written
			}
		} else if given.value != nil {
			preview.Value = known.labelFor(ctx, given.value)
		}
		preview.Sure = preview.Value != nil && given.confidence >= known.rule.Threshold
		shown = append(shown, preview)
	}
	return shown, nil
}
