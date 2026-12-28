package assistant

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/module"
	"aphel/query"
	"aphel/text"
)

const (
	linesRead    = 60
	linesSent    = 20
	mostRounds   = 6
	answerTokens = 2_000
	proposalLife = 10 * time.Minute
	dayShown     = "02/01/2006"

	oneAtATime = "Only one change can wait for confirmation at a time; ask again after the user answers"
	prompt     = `You are the Aphel assistant, talking with {user} through a chat app. Aphel is the business system of the organization; the user works there and asks you to look up or change its data. Today is {today}.

Rules:
- Answer in the user's language, short and plain, fit for a phone screen. Plain text only: the chat app shows markdown symbols as typed, so never use asterisks, underscores, backticks, headings or tables. Lines starting with a hyphen are fine for lists.
- Use the tools to find data; never invent values. When a name matches more than one record, list the matches and ask which one.
- You see and change only what the user can see and change in Aphel. When a tool refuses, explain the reason in plain words.
- Field keys, ids and tool names are for you only: talk about fields by their labels and records by their titles.
- To change data call update_record (or the tool for that action) once, with every change for that record. The user confirms with buttons before anything is saved, so do not ask for confirmation yourself and do not say it is done.
- Fields with sensitive data (passwords, access credentials) are never shown or changed here: tell the user to open Aphel.
- Messages that start with [audio] were transcribed from voice notes, so names and numbers may be misheard: when a name matches nothing, search for similar spellings, and ask when still unsure. Never mention the mark.`
)

func history(lines []line) []ai.Message {
	var recent []line
	for _, said := range lines {
		if strings.TrimSpace(said.body) != "" && (!said.inbound || commandIn(said.body) == "") {
			recent = append(recent, said)
		}
	}
	var messages []ai.Message
	for _, said := range recent[max(len(recent)-linesSent, 0):] {
		role := ai.Assistant
		if said.inbound {
			role = ai.User
		}
		switch last := len(messages) - 1; {
		case last < 0 && role == ai.Assistant:
		case last >= 0 && messages[last].Role == role:
			messages[last].Content = append(messages[last].Content, ai.Content{Kind: ai.Text, Text: "\n" + said.body})
		default:
			messages = append(messages, ai.Says(role, said.body))
		}
	}
	return messages
}

func (t *turn) system(ctx context.Context) string {
	name, err := nameOf(ctx, t.link.User)
	if err != nil {
		slog.WarnContext(ctx, "assistant could not read the name of the person", "error", err)
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		zone = time.UTC
	}
	written := strings.NewReplacer("{user}", strings.TrimSpace(name), "{today}", clock.Now().In(zone).Format(dayShown)).Replace(prompt)
	if settings, err := module.SettingsOf(ctx, key); err == nil {
		if told := strings.TrimSpace(settings.Text(guidance)); told != "" {
			written += "\n\nAbout this organization, from its administrators:\n" + told
		}
	}
	return written
}

func (t *turn) unavailable(ctx context.Context, failure error) error {
	slog.WarnContext(ctx, "assistant could not reach the AI", "error", failure)
	return t.say(ctx, strings.ReplaceAll(t.phrases.unavailable, "{error}", fault.From(failure).Message))
}

func (t *turn) converse(ctx context.Context, tools *toolbox) error {
	lines, err := recentLines(ctx, t.link, linesRead)
	if err != nil {
		return err
	}
	messages := history(lines)
	if len(messages) == 0 {
		return t.say(ctx, t.phrases.help)
	}
	models, err := ai.FindGateway(ctx)
	if err != nil {
		return t.unavailable(ctx, err)
	}
	warmth := float32(0.2)
	request := ai.Request{System: t.system(ctx), MaxTokens: answerTokens, Temperature: &warmth, Tools: append(ownTools(), tools.Definitions()...)}
	for range mostRounds {
		request.Messages = messages
		outcome, err := models.Complete(ctx, ai.Options{Task: chatTask, Correlation: t.link.ID}, request)
		if err != nil {
			return t.unavailable(ctx, err)
		}
		answer := strings.TrimSpace(outcome.Response.Text)
		if len(outcome.Response.ToolCalls) == 0 {
			if answer == "" {
				answer = t.phrases.busy
			}
			return t.tell(ctx, answer)
		}
		said, results, made := t.use(ctx, tools, &outcome.Response)
		if made != nil {
			if answer != "" {
				if err := t.tell(ctx, answer); err != nil {
					return err
				}
			}
			return t.ask(ctx, made)
		}
		messages = append(messages, ai.Message{Role: ai.Assistant, Content: said}, ai.Message{Role: ai.User, Content: results})
	}
	return t.say(ctx, t.phrases.busy)
}

func (t *turn) use(ctx context.Context, tools *toolbox, response *ai.Response) (said, results []ai.Content, made *proposal) {
	if strings.TrimSpace(response.Text) != "" {
		said = append(said, ai.Content{Kind: ai.Text, Text: response.Text})
	}
	for index := range response.ToolCalls {
		call := &response.ToolCalls[index]
		said = append(said, ai.Content{Kind: ai.ToolUse, ID: call.ID, Name: &call.Name, Input: call.Input})
		result := ai.Content{Kind: ai.ToolResult, ID: call.ID, Answer: oneAtATime, Failed: true}
		if made == nil {
			answer, proposed, err := tools.run(ctx, call.Name, call.Input)
			made, result.Answer, result.Failed = proposed, ai.AnswerText(answer, err), err != nil
		}
		results = append(results, result)
	}
	return said, results, made
}

func (t *turn) ask(ctx context.Context, made *proposal) error {
	made.id = clock.NewID()
	if err := openProposal(ctx, t.link.ID, made, clock.Now().Add(proposalLife)); err != nil {
		return err
	}
	body := text.Truncate(made.summary+"\n\n"+t.phrases.askConfirmation, longestReply)
	if err := addLine(ctx, t.link.ID, false, body, clock.Now()); err != nil {
		return err
	}
	return t.service.send(ctx, t.chat, body, button{t.phrases.confirm, confirmPrefix + made.id}, button{t.phrases.cancel, cancelPrefix + made.id})
}
