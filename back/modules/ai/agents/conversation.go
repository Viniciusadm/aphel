package agents

import (
	"context"
	"fmt"
	"strings"

	"aphel/access"
	"aphel/change"
	contract "aphel/contracts/agents"
	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/modules/ai/gateway"
	"aphel/organization"
	"aphel/text"
)

const (
	conversationMode = "conversation"
	codeConversation = "ai_agents_conversation_failed"
	mostLines        = 30
	longestReply     = 1_000
)

type chatAnswer struct {
	Reply   string           `json:"reply"`
	Outcome contract.Outcome `json:"outcome"`
	Summary string           `json:"summary"`
}

func chatSchema() *ai.OutputSchema {
	return &ai.OutputSchema{Name: "chat_answer", Schema: object(map[string]any{
		"reply":   map[string]any{"type": "string", "description": "The next message to the customer"},
		"outcome": map[string]any{"type": "string", "enum": contract.Continue.Choices()},
		"summary": map[string]any{"type": "string", "description": "One or two sentences on what the customer wants and what was done, for the team"},
	}, "reply", "outcome", "summary")}
}

func messagesOf(transcript []contract.Line) []ai.Message {
	var messages []ai.Message
	for _, line := range transcript[max(len(transcript)-mostLines, 0):] {
		body := strings.TrimSpace(line.Body)
		if body == "" {
			continue
		}
		role := ai.Assistant
		if line.Inbound {
			role = ai.User
		}
		if last := len(messages) - 1; last >= 0 && messages[last].Role == role {
			messages[last].Content = append(messages[last].Content, ai.Content{Kind: ai.Text, Text: "\n" + body})
		} else {
			messages = append(messages, ai.Says(role, body))
		}
	}
	if len(messages) > 0 && messages[0].Role != ai.User {
		messages = messages[1:]
	}
	if len(messages) == 0 {
		return asked("(the customer has not written anything yet)")
	}
	return messages
}

func addingToLast(messages []ai.Message, content string) []ai.Message {
	last := len(messages) - 1
	if messages[last].Role != ai.User {
		return append(messages, ai.Says(ai.User, content))
	}
	messages[last].Content = append(messages[last].Content, ai.Content{Kind: ai.Text, Text: content})
	return messages
}

type conversations struct{}

func (conversations) Agents(ctx context.Context) ([]contract.Agent, error) {
	known, err := All(ctx)
	if err != nil {
		return nil, err
	}
	found := []contract.Agent{}
	for index := range known {
		if known[index].Enabled {
			found = append(found, contract.Agent{ID: known[index].ID, Name: known[index].Name})
		}
	}
	return found, nil
}

func (conversations) Converse(ctx context.Context, question contract.Question) (*contract.Reply, error) {
	agent, err := findAgent(ctx, question.AgentID)
	if err != nil {
		return nil, err
	}
	if agent == nil || !agent.Enabled {
		return nil, noAgent()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	acting := access.With(ctx, scope.ActingAs(contract.ActorKind, agent.ID))
	subject := change.Ref{Type: contract.ConversationRecord, ID: question.Conversation}
	w := &worker{agent: agent, task: ConverseTask}
	if question.Party != nil {
		subject, w.behalf = *question.Party, &contract.Behalf{Party: *question.Party, Conversation: question.Conversation}
	}
	if w.system, err = chatPrompt(acting, agent, &question); err != nil {
		return nil, err
	}
	if w.tools, err = granted(acting, agent, forCustomers); err != nil {
		return nil, err
	}
	w.run = newRun(agent, subject, conversationMode, nil)
	if err := keepRun(ctx, w.run); err != nil {
		return nil, err
	}
	answer, failure := w.chat(acting, messagesOf(question.Transcript))
	if err := w.run.finish(acting, w.position, answer, failure); err != nil {
		return nil, err
	}
	if failure != nil {
		return nil, fault.New(fault.Unavailable, codeConversation, "the agent could not answer: "+fault.From(failure).Error())
	}
	return &contract.Reply{RunID: w.run.ID, Text: text.Truncate(strings.TrimSpace(answer.Reply), longestReply), Outcome: answer.Outcome, Summary: answer.Summary}, nil
}

func (w *worker) chat(ctx context.Context, messages []ai.Message) (*chatAnswer, error) {
	looked, err := w.gather(ctx, messages, usualRounds, never)
	if err != nil {
		return nil, err
	}
	return conclude[chatAnswer](ctx, w, addingToLast(messages, withFindings("Answer the customer now.", looked.findings)), chatSchema())
}

func customerOf(ctx context.Context, party *change.Ref) (string, error) {
	if party == nil {
		return "", nil
	}
	contexts, err := ai.FindContexts(ctx)
	if err != nil {
		return "", err
	}
	built, err := contexts.Build(ctx, party.Type, party.ID, ai.RecordOnly)
	if err != nil {
		return "", nil
	}
	return built.Text, nil
}

func chatPrompt(ctx context.Context, agent *Agent, question *contract.Question) (string, error) {
	customer, err := customerOf(ctx, question.Party)
	if err != nil {
		return "", err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return "", err
	}
	system := agent.guided(fmt.Sprintf(`You are "%s", talking with a customer of the organization through a chat channel. Today is %s. `+
		`Write in %s, in short chat messages without Markdown headings, at most %d characters. `+
		`Use the tools to look things up or act only for this customer; never claim you did something a tool did not confirm. `+
		`When the customer's request is answered, set outcome to resolved. When you cannot help, the customer asks for a person, `+
		`or the request needs a human decision, set outcome to handoff and tell the customer a person will continue. Otherwise use continue. %s`,
		agent.Name, gateway.DayIn(profile), gateway.LanguageOf(profile.Locale), longestReply, dataRule))
	if strings.TrimSpace(question.Goal) != "" {
		system += "\n\nWhat this conversation is for:\n" + question.Goal
	}
	if customer != "" {
		system += "\n\n<record_data>\n" + customer + "\n</record_data>"
	}
	return system, nil
}
