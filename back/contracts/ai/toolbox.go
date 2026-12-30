package ai

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/text"
)

const longestAnswer = 8_000

type Toolbox []*module.OperationEntry

func Tools(ctx context.Context) (Toolbox, error) {
	declared, err := module.Extensions[*module.OperationEntry](ctx)
	return slices.DeleteFunc(slices.Clone(Toolbox(declared)), func(entry *module.OperationEntry) bool { return !entry.Spec.AI }), err
}

func ToolName(key string) string { return strings.ReplaceAll(key, ".", "__") }

func (t Toolbox) find(matches func(*module.OperationEntry) bool) *module.OperationEntry {
	if position := slices.IndexFunc(t, matches); position >= 0 {
		return t[position]
	}
	return nil
}

func (t Toolbox) Find(key string) *module.OperationEntry {
	return t.find(func(entry *module.OperationEntry) bool { return entry.Key == key })
}

func (t Toolbox) Named(name string) *module.OperationEntry {
	return t.find(func(entry *module.OperationEntry) bool { return ToolName(entry.Key) == name })
}

func (t Toolbox) Definitions() []Tool {
	tools := make([]Tool, len(t))
	for index, entry := range t {
		tools[index] = Tool{Name: ToolName(entry.Key), Description: entry.Spec.Description, Input: entry.Spec.Input}
		if entry.Spec.Input == nil {
			tools[index].Input = map[string]any{"type": "object"}
		}
	}
	return tools
}

func Written(value any) string {
	written, err := payload.Encode(value)
	if err != nil {
		return "null"
	}
	return string(written)
}

func AnswerText(answer any, failure error) string {
	if failure == nil {
		return text.Truncate(Written(answer), longestAnswer)
	}
	return text.Truncate("The tool failed: "+Explain(failure), longestAnswer)
}

func Explain(failure error) string {
	known := fault.From(failure)
	if len(known.Fields) > 0 {
		details := make([]string, len(known.Fields))
		for index, problem := range known.Fields {
			details[index] = problem.Field + ": " + problem.Message
		}
		return fmt.Sprintf("%s (%s)", known.Error(), strings.Join(details, "; "))
	}
	var details any
	if known.Details == nil || payload.Convert(known.Details, &details) != nil || details == nil {
		return known.Error()
	}
	return fmt.Sprintf("%s (%s)", known.Error(), Written(details))
}
