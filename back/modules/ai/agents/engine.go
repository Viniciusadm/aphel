package agents

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"aphel/clock"
	contract "aphel/contracts/agents"
	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/text"
)

const (
	usualRounds    = 4
	answerTokens   = 4_096
	longestFinding = 6_000
	longestThought = 2_000
	codeShape      = "ai_invalid_response"
	unavailable    = "This tool is not available to this agent here."

	gatherWarmth   float32 = 0.2
	concludeWarmth float32 = 0.3
)

type finding map[string]any

type worker struct {
	run      *run
	agent    *Agent
	task     string
	system   string
	tools    ai.Toolbox
	behalf   *contract.Behalf
	position int
}

type heldCall struct {
	entry *module.OperationEntry
	input json.RawMessage
}

type gathered struct {
	findings []finding
	held     *heldCall
	rounds   int
}

func (w *worker) options() ai.Options {
	subject := w.run.subject()
	return ai.Options{Task: w.task, Tier: w.agent.tier(), Record: &subject, Correlation: w.run.ID, Agent: w.agent.ID}
}

func (w *worker) note(ctx context.Context, taken *step, failure error, since time.Time) error {
	w.position++
	taken.ID, taken.Run, taken.Position = clock.NewID(), w.run.ID, w.position
	taken.StartedAt, taken.Duration = clock.ExactAt(since), time.Since(since).Milliseconds()
	if failure != nil {
		message := text.Truncate(fault.From(failure).Error(), longestError)
		taken.Error = &message
	}
	return keepStep(ctx, taken)
}

func (w *worker) noteTool(ctx context.Context, key, status string, input json.RawMessage, problem string) error {
	taken := &step{Kind: stepTool, Tool: &key, Input: input, Status: status}
	if problem != "" {
		taken.Error = &problem
	}
	return w.note(ctx, taken, nil, clock.Now())
}

func (w *worker) ask(ctx context.Context, request ai.Request, describe func(*ai.Outcome) (any, error)) (*ai.Outcome, error) {
	models, err := ai.FindGateway(ctx)
	if err != nil {
		return nil, err
	}
	since := clock.Now()
	request.System, request.MaxTokens = w.system, answerTokens
	outcome, err := models.Complete(ctx, w.options(), request)
	if err != nil {
		if noted := w.note(ctx, &step{Kind: stepModel, Status: stepFailed}, err, since); noted != nil {
			return nil, noted
		}
		return nil, err
	}
	taken := &step{Kind: stepModel, Status: stepDone, Model: &outcome.Model, Call: &outcome.CallID}
	output, refusal := describe(outcome)
	if taken.Output = output; refusal != nil {
		taken.Status = stepFailed
	}
	if err := w.note(ctx, taken, refusal, since); err != nil {
		return nil, err
	}
	return outcome, refusal
}

func thought(outcome *ai.Outcome) (any, error) {
	names := make([]string, len(outcome.Response.ToolCalls))
	for index, call := range outcome.Response.ToolCalls {
		names[index] = call.Name
	}
	return map[string]any{"text": text.Truncate(outcome.Response.Text, longestThought), "tool_calls": names}, nil
}

func (w *worker) use(ctx context.Context, entry *module.OperationEntry, input json.RawMessage) (content string, failed bool, found finding, err error) {
	since := clock.Now()
	acting := ctx
	if w.behalf != nil {
		acting = contract.OnBehalfOf(ctx, *w.behalf)
	}
	answer, failure := entry.Invoke(acting, input)
	if failure == nil {
		answer, failure = plain(answer)
	}
	content = ai.AnswerText(answer, failure)
	taken := &step{Kind: stepTool, Tool: &entry.Key, Input: input, Status: stepDone}
	if failure != nil {
		taken.Status = stepFailed
	} else {
		taken.Output = answer
		found = finding{"tool": entry.Key, "input": input, "result": text.Truncate(content, longestFinding)}
	}
	return content, failure != nil, found, w.note(ctx, taken, failure, since)
}

func never(*module.Spec) bool { return false }

func (w *worker) gather(ctx context.Context, messages []ai.Message, rounds int, holds func(*module.Spec) bool) (*gathered, error) {
	made := &gathered{}
	if len(w.tools) == 0 {
		return made, nil
	}
	warmth := gatherWarmth
	messages = append([]ai.Message{}, messages...)
	for made.rounds < rounds {
		made.rounds++
		outcome, err := w.ask(ctx, ai.Request{Messages: messages, Temperature: &warmth, Tools: w.tools.Definitions()}, thought)
		if err != nil {
			return nil, err
		}
		if len(outcome.Response.ToolCalls) == 0 {
			break
		}
		said := ai.Message{Role: ai.Assistant}
		if strings.TrimSpace(outcome.Response.Text) != "" {
			said.Content = append(said.Content, ai.Content{Kind: ai.Text, Text: outcome.Response.Text})
		}
		results := ai.Message{Role: ai.User}
		for index := range outcome.Response.ToolCalls {
			call := &outcome.Response.ToolCalls[index]
			said.Content = append(said.Content, ai.Content{Kind: ai.ToolUse, ID: call.ID, Name: &call.Name, Input: call.Input})
			entry := w.tools.Named(call.Name)
			if entry != nil && holds(&entry.Spec) {
				made.held = &heldCall{entry, call.Input}
				return made, nil
			}
			result, err := w.answer(ctx, entry, call, made)
			if err != nil {
				return nil, err
			}
			results.Content = append(results.Content, result)
		}
		messages = append(messages, said, results)
	}
	return made, nil
}

func (w *worker) answer(ctx context.Context, entry *module.OperationEntry, call *ai.ToolCall, made *gathered) (ai.Content, error) {
	if entry == nil {
		return ai.Content{Kind: ai.ToolResult, ID: call.ID, Answer: unavailable, Failed: true}, w.noteTool(ctx, call.Name, stepRefused, call.Input, unavailable)
	}
	content, failed, found, err := w.use(ctx, entry, call.Input)
	if found != nil {
		made.findings = append(made.findings, found)
	}
	return ai.Content{Kind: ai.ToolResult, ID: call.ID, Answer: content, Failed: failed}, err
}

func withFindings(content string, findings []finding) string {
	if len(findings) == 0 {
		return content
	}
	shown, err := plain(findings)
	if err != nil {
		return content
	}
	return content + "\n<tool_findings>\n" + ai.Written(shown) + "\n</tool_findings>"
}

func conclude[T any](ctx context.Context, w *worker, messages []ai.Message, output *ai.OutputSchema) (*T, error) {
	warmth := concludeWarmth
	answer := new(T)
	_, err := w.ask(ctx, ai.Request{Messages: messages, Temperature: &warmth, Output: output}, func(outcome *ai.Outcome) (any, error) {
		if outcome.Response.Output == nil || payload.DecodeValues(outcome.Response.Output, answer, "answer") != nil {
			return nil, fault.New(fault.Unavailable, codeShape, "the AI answer did not follow the expected format; try again")
		}
		return answer, nil
	})
	return answer, err
}

func asked(content string) []ai.Message { return []ai.Message{ai.Says(ai.User, content)} }
