package dialogue

import (
	"context"
	"encoding/json"
	"strings"

	"aphel/change"
	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/payload"
	"aphel/text"
)

const (
	Question = "question"
	Proposal = "proposal"

	LongestLine = 2_000
	mostLines   = 30
	mostOptions = 4
	finish      = "Send the proposal now with what you know."
)

type Line struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type Input struct {
	Lines []Line `json:"lines,default"`
}

type Turn struct {
	Task      string
	About     change.Ref
	System    string
	Name      string
	Schema    any
	MaxTokens int
	Answers   int
	Lines     []Line
}

func recent(lines []Line) []Line { return lines[max(0, len(lines)-mostLines):] }

func said(line *Line) string { return text.Truncate(strings.TrimSpace(line.Text), LongestLine) }

func Answers(lines []Line) []string {
	var answers []string
	for _, line := range recent(lines) {
		if answer := said(&line); line.Role == string(ai.User) && answer != "" {
			answers = append(answers, answer)
		}
	}
	return answers
}

func Tidy(items []string) []string {
	kept := []string{}
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			kept = append(kept, item)
		}
	}
	return kept
}

func Options(written []string) []string {
	options := Tidy(written)
	return options[:min(len(options), mostOptions)]
}

func KindOf(written string) string {
	if strings.TrimSpace(written) == Proposal {
		return Proposal
	}
	return Question
}

func Strings() any { return map[string]any{"type": "array", "items": map[string]any{"type": "string"}} }

func Shape(properties map[string]any, order ...string) any {
	return map[string]any{"type": "object", "properties": properties, "required": order, "additionalProperties": false}
}

func Written() any { return map[string]any{"type": "string"} }

func Among(choices ...string) any { return map[string]any{"type": "string", "enum": choices} }

func (t *Turn) messages(context string) []ai.Message {
	messages, answers := []ai.Message{ai.Says(ai.User, context)}, 0
	for _, line := range recent(t.Lines) {
		role := ai.User
		switch line.Role {
		case string(ai.Assistant):
			role = ai.Assistant
		case string(ai.User):
			answers++
		}
		if body := said(&line); body != "" {
			messages = append(messages, ai.Says(role, body))
		}
	}
	if answers >= t.Answers {
		messages = append(messages, ai.Says(ai.User, finish))
	}
	return messages
}

func (t *Turn) Ask(ctx context.Context, about, answer any) error {
	gateway, err := ai.FindGateway(ctx)
	if err != nil {
		return err
	}
	described, err := payload.Encode(about)
	if err != nil {
		return err
	}
	warmth := float32(0.2)
	outcome, err := gateway.Complete(ctx, ai.Options{Task: t.Task, Record: &t.About}, ai.Request{
		System: t.System, Messages: t.messages(string(described)), MaxTokens: t.MaxTokens, Temperature: &warmth, Output: &ai.OutputSchema{Name: t.Name, Schema: t.Schema},
	})
	if err != nil {
		return err
	}
	content := Object(&outcome.Response)
	if content == nil {
		return fault.New(fault.Unavailable, ai.CodeUnavailable, "the AI did not answer in the expected shape")
	}
	return json.Unmarshal(content, answer)
}

func Object(response *ai.Response) json.RawMessage {
	if len(response.Output) > 0 && string(response.Output) != "null" {
		return response.Output
	}
	start, end := strings.Index(response.Text, "{"), strings.LastIndex(response.Text, "}")
	if start < 0 || end < start || !json.Valid([]byte(response.Text[start:end+1])) {
		return nil
	}
	return json.RawMessage(response.Text[start : end+1])
}

func Part[T any](written json.RawMessage) T {
	var found, none T
	if json.Unmarshal(written, &found) != nil {
		return none
	}
	return found
}
