package tickets

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/agents"
	"aphel/contracts/crm"
	"aphel/contracts/tasks"
	"aphel/contracts/tickets"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/payload"
	"aphel/record"
	"aphel/text"
)

const (
	codeOtherTicket = "ticket_tool_other_record"
	codeForPeople   = "ticket_task_not_completable"
	notAnID         = "must be a UUID"
)

var (
	tasksOperation    = module.Operation[ticketInput, *ticketTasks]{Key: "tickets.tasks"}
	completeOperation = module.Operation[completeInput, *completedTask]{Key: "tickets.complete_task"}
	changeOperation   = module.Operation[changeInput, *changedTicket]{Key: "tickets.change"}
)

type ticketInput struct {
	_        payload.Strict
	TicketID string `json:"ticket_id"`
}

type completeInput struct {
	_        payload.Strict
	TicketID string `json:"ticket_id"`
	TaskID   string `json:"task_id"`
}

type changeInput struct {
	_        payload.Strict
	TicketID string  `json:"ticket_id"`
	Stage    *string `json:"stage"`
	Priority *string `json:"priority"`
	OwnerID  *string `json:"owner_id"`
	TeamID   *string `json:"team_id"`
}

type ticketTask struct {
	ID      string `json:"task_id"`
	Title   any    `json:"title"`
	Status  any    `json:"status"`
	OwnerID any    `json:"owner_id"`
	DueAt   any    `json:"due_at"`
	ForAI   bool   `json:"ai_can_complete"`
}

type stageChoice struct {
	id        string
	Name      string        `json:"name"`
	Situation workflow.Kind `json:"situation"`
}

type ticketTasks struct {
	Tasks  []ticketTask  `json:"tasks"`
	Stages []stageChoice `json:"stages"`
}

type completedTask struct {
	ID     string `json:"task_id"`
	Status string `json:"status"`
}

type changedTicket struct {
	ID      string        `json:"ticket_id"`
	Changed record.Values `json:"changed"`
}

func identified(description string) any {
	shape := map[string]any{"type": "string", "format": "uuid"}
	if description != "" {
		shape["description"] = description
	}
	return shape
}

var (
	handledTicket = identified("Id of the ticket being handled")
	agentTools    = []any{
		module.Handle(tasksOperation, module.Spec{
			Description: "Tasks the service created on the ticket and the stages it can move to: { ticket_id } -> { tasks: [{ task_id, title, status, owner_id, due_at, ai_can_complete }], stages: [{ name, situation }] }",
			Labels:      field.Localized("Ticket tasks", "Tarefas do chamado"), Effect: module.Reads, AI: true, Output: anything,
			Input: object(map[string]any{"ticket_id": handledTicket}, "ticket_id"),
		}, listTasks),
		module.Handle(completeOperation, module.Spec{
			Description: "Mark a task of the ticket as done; an agent may only complete tasks marked ai_can_complete: { ticket_id, task_id } -> { task_id, status }",
			Labels:      field.Localized("Complete a ticket task", "Concluir tarefa do chamado"), Effect: module.Writes, AI: true, Output: anything,
			Input: object(map[string]any{"ticket_id": handledTicket, "task_id": identified("")}, "ticket_id", "task_id"),
		}, completeTask),
		module.Handle(changeOperation, module.Spec{
			Description: "Change the stage (by name), priority, owner or team of the ticket: { ticket_id, stage?, priority?: low|normal|high|urgent, owner_id?, team_id? } -> { ticket_id, changed }",
			Labels:      field.Localized("Change the ticket", "Alterar o chamado"), Effect: module.Writes, AI: true, Output: anything,
			Input: object(map[string]any{
				"ticket_id": handledTicket, "stage": map[string]any{"type": "string", "description": "Name of the stage, as listed by tickets.tasks"},
				"priority": map[string]any{"type": "string", "enum": record.Priorities}, "owner_id": identified("User who becomes responsible"), "team_id": identified(""),
			}, "ticket_id"),
		}, changeTicket),
	}
)

func invalidTool(field, problem string) error {
	return desk.Refused(codeInvalidTool, "invalid tool input", field, problem)
}

func handled(ctx context.Context, written string, permission access.Permission) (string, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return "", invalidTool("ticket_id", notAnID)
	}
	subject, working := agents.CurrentSubject(ctx)
	if !working {
		return id, access.Require(ctx, permission)
	}
	if subject != desk.Ref(id) {
		return "", fault.New(fault.Forbidden, codeOtherTicket, "this tool only works on the ticket being handled")
	}
	return id, nil
}

func stageChoices(ctx context.Context, id string) ([]stageChoice, error) {
	_, stages, err := desk.StageOf(ctx, id)
	choices := []stageChoice{}
	for _, stage := range stages {
		if stage.Active {
			choices = append(choices, stageChoice{stage.ID, stage.Name, stage.Kind})
		}
	}
	return choices, err
}

func listTasks(ctx context.Context, input ticketInput) (*ticketTasks, error) {
	id, err := handled(ctx, input.TicketID, tickets.Read)
	if err != nil {
		return nil, err
	}
	links, err := taskLinks(ctx, id)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, link := range links {
		if link.task != nil {
			ids = append(ids, *link.task)
		}
	}
	found, err := desk.LoadAll(ctx, crm.Activity, ids)
	if err != nil {
		return nil, err
	}
	known := map[string]record.Values{}
	for _, task := range found {
		known[desk.Text(task, "id")] = task
	}
	output := &ticketTasks{Tasks: []ticketTask{}}
	for _, link := range links {
		if link.task == nil || known[*link.task] == nil {
			continue
		}
		task := known[*link.task]
		output.Tasks = append(output.Tasks, ticketTask{*link.task, task["title"], task["status"], task[owner], task["due_at"], link.forAI})
	}
	output.Stages, err = stageChoices(ctx, id)
	return output, err
}

func completeTask(ctx context.Context, input completeInput) (*completedTask, error) {
	id, err := handled(ctx, input.TicketID, tickets.Update)
	if err != nil {
		return nil, err
	}
	task, valid := clock.ParseID(strings.TrimSpace(input.TaskID))
	if !valid {
		return nil, invalidTool("task_id", notAnID)
	}
	links, err := taskLinks(ctx, id)
	if err != nil {
		return nil, err
	}
	position := slices.IndexFunc(links, func(link taskLink) bool { return link.task != nil && *link.task == task })
	if position < 0 {
		return nil, invalidTool("task_id", "not a task of this ticket")
	}
	if _, working := agents.CurrentSubject(ctx); working && !links[position].forAI {
		return nil, fault.New(fault.Forbidden, codeForPeople, "this task must be completed by a person")
	}
	if _, err := tasks.CompleteTask.Call(ctx, tasks.Created{ID: task}); err != nil {
		return nil, err
	}
	return &completedTask{task, "done"}, nil
}

func (i *changeInput) values(ctx context.Context, id string) (record.Values, error) {
	values := record.Values{}
	if wanted := written(i.Stage); wanted != "" {
		choices, err := stageChoices(ctx, id)
		if err != nil {
			return nil, err
		}
		position := slices.IndexFunc(choices, func(choice stageChoice) bool { return text.Fold(choice.Name) == text.Fold(wanted) })
		if position < 0 {
			names := make([]string, len(choices))
			for index := range choices {
				names[index] = choices[index].Name
			}
			return nil, invalidTool("stage", "unknown stage; use one of: "+strings.Join(names, ", "))
		}
		values["stage_id"] = choices[position].id
	}
	if priority := written(i.Priority); priority != "" {
		values["priority"] = priority
	}
	for _, chosen := range []struct {
		key   string
		value *string
	}{{owner, i.OwnerID}, {team, i.TeamID}} {
		if value := written(chosen.value); value != "" {
			if _, valid := clock.ParseID(value); !valid {
				return nil, invalidTool(chosen.key, notAnID)
			}
			values[chosen.key] = value
		}
	}
	if len(values) == 0 {
		return nil, invalidTool("ticket_id", "inform at least one change")
	}
	return values, nil
}

func changeTicket(ctx context.Context, input changeInput) (*changedTicket, error) {
	id, err := handled(ctx, input.TicketID, tickets.Update)
	if err != nil {
		return nil, err
	}
	values, err := input.values(ctx, id)
	if err != nil {
		return nil, err
	}
	return &changedTicket{id, values}, desk.Change(ctx, tickets.Ticket, id, values)
}
