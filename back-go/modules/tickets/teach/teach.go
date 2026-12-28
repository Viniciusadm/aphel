package teach

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/access"
	"aphel/administration"
	"aphel/contracts/ai"
	"aphel/contracts/aiknowledge"
	"aphel/contracts/services"
	"aphel/contracts/tickets"
	"aphel/httpapi"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/dialogue"
	"aphel/record"
	"aphel/text"
)

const (
	teachTask          = "tickets.teach"
	codeNotFound       = "ticket_not_found"
	codeInvalid        = "ticket_teach_invalid"
	longestDescription = 4_000
	mostAnswers        = 6
	mostTokens         = 2_500

	prompt = "You help a person at a service team teach the system how to handle a kind of request it does not know yet. You receive the ticket the system could not handle, the services the team already offers, the teams, whether a knowledge base exists and, in ai_gap, what the AI said it was missing when it gave up, if it said anything. Talk to the person in the organization's language, in short, plain sentences, never with technical words such as field, record, JSON or prompt.\n\nYour goal is what the system lacked: a service it can match next time, an answer it could not find, or both. When a knowledge base exists, write one article with what the team and the AI should know to answer.\n\nHow to talk:\n- Ask one question per turn, at most one or two sentences, and offer 2 to 4 short answers in options when the answer is a choice. The person can always type something else.\n- Never ask what you can infer from the ticket or from common sense for this kind of business. Cover only what is missing among: what the request is and when it applies, which team handles it, what must be asked of the customer, the steps the team follows and how long they take, what the customer should be told, and finally whether the AI may handle it alone (answers and sends documents, with a person approving each message) or should only help the team (recommended unless the documents the AI would send are stored in the system).\n- After at most four questions, or as soon as you know enough, or when the person asks you to finish, send a proposal. When the person asks for changes to a proposal, send a new complete proposal.\n- The ticket may already carry a service (current_service) that the system picked by mistake: judge only from what the customer asked, never keep it because it is there.\n- When the ticket's current service fits and ai_gap says the AI only lacked information (such as office hours, an address, a price list or a procedure that is not written down), keep that service: propose it with existing_service_id set and empty service.ai_instructions, ask the person only for the missing facts, and put them in the article. Do not ask about teams, steps or modes then.\n- If one of the existing services already covers this request, say so and propose it with existing_service_id set, putting in service.ai_instructions only one or two sentences to add to that service so the system matches it next time; leave the other service fields empty.\n\nProposal rules:\n- service.name: short, how the team calls it. service.description: one sentence for people. service.ai_instructions: when to use this service, with the words customers use, and anything the AI must know to handle it.\n- service.team_id: one of the given team ids, or empty. service.default_priority: low, normal, high or urgent. service.execution_mode: assisted, autonomous or manual.\n- service.required_info: what must be collected from the customer, one short item each.\n- service.tasks: the steps, one per item, in order. Prefix with \"[IA] \" a step the AI can finish itself (asking the customer for missing information, sending an answer) and end with \" (N dias)\" or \" (N days)\" when the step has a deadline in days.\n- article: title, one-sentence summary and a body in plain text with short paragraphs or lists, using only what the person said or what is clearly true; never invent prices, deadlines or legal rules. Leave the article title empty when there is no knowledge base or nothing worth writing.\n- message: for a question, the question; for a proposal, one or two sentences saying what will be created and that the person can ask for changes."
)

var (
	Task  = ai.Task{Key: teachTask, Tier: ai.Strong, LabelPT: "Ensinar a IA um pedido novo", LabelEN: "Teach the AI a new request"}
	modes = []string{services.Assisted, services.Autonomous, services.Manual}
)

type input struct {
	Lines []dialogue.Line `json:"lines,default"`
	Gap   string          `json:"gap,default"`
}

type serviceDraft struct {
	Name         string   `json:"name,default"`
	Description  string   `json:"description,default"`
	Instructions string   `json:"ai_instructions,default"`
	TeamID       string   `json:"team_id,default"`
	Priority     string   `json:"default_priority,default"`
	Execution    string   `json:"execution_mode,default"`
	Required     []string `json:"required_info,default"`
	Tasks        []string `json:"tasks,default"`
}

type articleDraft struct {
	Title   string `json:"title,default"`
	Summary string `json:"summary,default"`
	Body    string `json:"body,default"`
}

type proposal struct {
	ExistingID   string       `json:"existing_service_id,default"`
	ExistingName string       `json:"existing_service_name,default"`
	TeamName     string       `json:"team_name,default"`
	Service      serviceDraft `json:"service,default"`
	Article      articleDraft `json:"article,default"`
}

type reply struct {
	Kind      string    `json:"kind"`
	Message   string    `json:"message"`
	Options   []string  `json:"options"`
	Proposal  *proposal `json:"proposal"`
	Knowledge bool      `json:"knowledge"`
}

type answer struct {
	Kind     string          `json:"kind"`
	Message  string          `json:"message"`
	Options  []string        `json:"options"`
	Existing string          `json:"existing_service_id"`
	Service  json.RawMessage `json:"service"`
	Article  json.RawMessage `json:"article"`
}

type team struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type offered struct {
	Description *string `json:"description"`
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	When        *string `json:"when_to_use"`
}

func Mount(r *httpapi.Group) {
	r.Post("/tickets/{id}/teach", desk.Answered(converse))
	r.Post("/tickets/{id}/teach/apply", desk.Answered(apply))
}

func schema() any {
	written, texts := dialogue.Written(), dialogue.Strings()
	service := dialogue.Shape(map[string]any{
		"name": written, "description": written, "ai_instructions": written, "team_id": written, "default_priority": dialogue.Among(record.Priorities...),
		"execution_mode": dialogue.Among(modes...), "required_info": texts, "tasks": texts,
	}, "name", "description", "ai_instructions", "team_id", "default_priority", "execution_mode", "required_info", "tasks")
	article := dialogue.Shape(map[string]any{"title": written, "summary": written, "body": written}, "title", "summary", "body")
	return dialogue.Shape(map[string]any{
		"kind": dialogue.Among(dialogue.Question, dialogue.Proposal), "message": written, "options": texts, "existing_service_id": written, "service": service, "article": article,
	}, "kind", "message", "options", "existing_service_id", "service", "article")
}

func teams(ctx context.Context) ([]team, error) {
	known, err := administration.AllTeams(ctx)
	listed := make([]team, len(known))
	for index := range known {
		listed[index] = team{known[index].ID, known[index].Name}
	}
	return listed, err
}

func named(known []team, id string) *team {
	position := slices.IndexFunc(known, func(candidate team) bool { return candidate.ID == id })
	if position < 0 {
		return nil
	}
	return &known[position]
}

func ticketOf(ctx context.Context, id string) (record.Values, error) {
	if err := access.Require(ctx, tickets.Update); err != nil {
		return nil, err
	}
	return desk.Named(ctx, tickets.Ticket, id, codeNotFound, "ticket not found")
}

func contextOf(ctx context.Context, ticket record.Values, known []team, knowledge bool, gap string) (any, error) {
	internal := desk.IsInternal(ticket)
	serving, err := desk.Serving(ctx, internal)
	if err != nil {
		return nil, err
	}
	var current *string
	service, listed := desk.ID(ticket, "service_id"), make([]offered, len(serving))
	for index := range serving {
		found := &serving[index]
		listed[index] = offered{found.Description, found.ID, found.Name, found.Instructions}
		if found.ID == service {
			current = &found.Name
		}
	}
	language, err := desk.Locale(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"language": language,
		"ticket": map[string]any{
			"subject": desk.Text(ticket, "subject"), "description": text.Truncate(desk.Text(ticket, "description"), longestDescription),
			"channel": desk.Text(ticket, "channel"), "internal_work": internal, "current_service": current,
		},
		"ai_gap": gap, "existing_services": listed, "teams": known, "knowledge_base": knowledge,
	}, nil
}

func converse(ctx context.Context, id string, asked *input) (*reply, error) {
	ticket, err := ticketOf(ctx, id)
	if err != nil {
		return nil, err
	}
	procedures, err := aiknowledge.FindProcedures(ctx)
	if err != nil {
		return nil, err
	}
	known, err := teams(ctx)
	if err != nil {
		return nil, err
	}
	about, err := contextOf(ctx, ticket, known, procedures != nil, text.Truncate(strings.TrimSpace(asked.Gap), dialogue.LongestLine))
	if err != nil {
		return nil, err
	}
	var written answer
	turn := dialogue.Turn{
		Task: teachTask, About: desk.Ref(desk.ID(ticket, "id")), System: prompt, Name: "teach", Schema: schema(),
		MaxTokens: mostTokens, Answers: mostAnswers, Lines: asked.Lines,
	}
	if err := turn.Ask(ctx, about, &written); err != nil {
		return nil, err
	}
	said := &reply{
		Kind: dialogue.KindOf(written.Kind), Message: strings.TrimSpace(written.Message), Options: dialogue.Options(written.Options), Knowledge: procedures != nil,
	}
	if said.Kind != dialogue.Proposal {
		return said, nil
	}
	if said.Proposal, err = proposalOf(ctx, &written, known); err == nil && procedures == nil {
		said.Proposal.Article = articleDraft{}
	}
	return said, err
}

func proposalOf(ctx context.Context, written *answer, known []team) (*proposal, error) {
	drafted := &proposal{
		ExistingID: strings.TrimSpace(written.Existing), Service: dialogue.Part[serviceDraft](written.Service), Article: dialogue.Part[articleDraft](written.Article),
	}
	found, err := existing(ctx, drafted.ExistingID)
	if err != nil {
		return nil, err
	}
	if found != nil {
		drafted.ExistingName = found.Name
	} else {
		drafted.ExistingID = ""
	}
	if responsible := named(known, drafted.Service.TeamID); responsible != nil {
		drafted.TeamName = responsible.Name
	} else {
		drafted.Service.TeamID = ""
	}
	drafted.Service.usual()
	drafted.Service.Required, drafted.Service.Tasks = dialogue.Tidy(drafted.Service.Required), dialogue.Tidy(drafted.Service.Tasks)
	return drafted, nil
}

func existing(ctx context.Context, written string) (*services.Service, error) {
	return desk.ServiceOf(ctx, desk.ID(record.Values{"id": written}, "id"))
}

func (d *serviceDraft) usual() {
	if !slices.Contains(record.Priorities, d.Priority) {
		d.Priority = record.Normal
	}
	if !slices.Contains(modes, d.Execution) {
		d.Execution = services.Assisted
	}
}
