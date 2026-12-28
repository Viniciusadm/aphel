package tickets

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/assignment"
	"aphel/contracts/crm"
	"aphel/contracts/services"
	"aphel/contracts/tasks"
	"aphel/contracts/tickets"
	"aphel/contracts/workflow"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/record"
)

const assignmentRule = "assignment_rule_id"

type ticketEvent struct {
	Changes []change.Field `json:"changes"`
}

func (e *ticketEvent) changed(field string) bool {
	return slices.ContainsFunc(e.Changes, func(changed change.Field) bool { return changed.Field == field })
}

func isTicketEvent(event string) bool { return event == created || event == updated }

func onTicket(follow func(ctx context.Context, event *change.Event) error) func(ctx context.Context, event change.Event) error {
	return func(ctx context.Context, event change.Event) error {
		if event.Record == nil || event.Record.Type != tickets.Ticket {
			return nil
		}
		return follow(desk.AsSystem(ctx), &event)
	}
}

func ruleOf(ctx context.Context) (string, error) {
	settings, err := module.SettingsOf(ctx, tickets.Key)
	if err != nil {
		return "", err
	}
	return desk.Text(record.Values{assignmentRule: settings.Text(assignmentRule)}, assignmentRule), nil
}

func distribute(ctx context.Context, event *change.Event) error {
	var happened ticketEvent
	if err := json.Unmarshal(event.Payload, &happened); err != nil {
		return err
	}
	opened := event.Type == created
	if !opened && (!happened.changed(team) || happened.changed(owner)) {
		return nil
	}
	rule, err := ruleOf(ctx)
	if err != nil || rule == "" {
		return err
	}
	selector, err := assignment.SelectorOf(ctx)
	if err != nil || selector == nil {
		return err
	}
	ticket, err := desk.Load(ctx, tickets.Ticket, event.Record.ID)
	if err != nil || ticket == nil || desk.Finished(ticket) {
		return err
	}
	current := desk.Text(ticket, owner)
	if opened && current != "" {
		return nil
	}
	_, err = selector.Assign(ctx, assignment.Request{
		Rule: rule, Record: *event.Record, Values: flat(ticket), OwnerField: owner, Source: "setting",
		IdempotencyKey: "tickets:" + event.Record.ID + ":" + event.ID, Keep: desk.Pointer(current),
	})
	return err
}

func flat(ticket record.Values) map[string]any {
	values := maps.Clone(map[string]any(ticket))
	custom, _ := values["custom_fields"].(map[string]any)
	if nested, ok := values["custom_fields"].(record.Values); ok {
		custom = nested
	}
	delete(values, "custom_fields")
	for key, value := range custom {
		if _, native := values[key]; !native {
			values[key] = value
		}
	}
	return values
}

type transferEvent struct {
	Transfer string   `json:"transfer_id"`
	Team     *string  `json:"team_id"`
	From     []string `json:"from_team_ids"`
	Undone   bool     `json:"undone"`
}

func followTransfer(ctx context.Context, event *change.Event) error {
	var moved transferEvent
	if err := json.Unmarshal(event.Payload, &moved); err != nil {
		return err
	}
	if moved.Transfer == "" {
		return nil
	}
	ticket, err := desk.Load(ctx, tickets.Ticket, event.Record.ID)
	if err != nil || ticket == nil {
		return err
	}
	made, err := findTransfer(ctx, moved.Transfer, event.Record.ID)
	if err != nil {
		return err
	}
	if moved.Undone {
		return moved.restore(ctx, event.Record.ID, ticket, made)
	}
	return moved.follow(ctx, event.Record.ID, ticket, made)
}

func transferring(ctx context.Context, id string, values record.Values) error {
	running, err := desk.Running(ctx, "tickets.transfer")
	if err != nil {
		return err
	}
	return desk.Change(running, tickets.Ticket, id, values)
}

func (t *transferEvent) follow(ctx context.Context, id string, ticket record.Values, made *transferred) error {
	current, target := desk.Text(ticket, team), written(t.Team)
	if desk.Finished(ticket) || current == target || current != "" && !slices.Contains(t.From, current) || made != nil && made.undone {
		return nil
	}
	if err := keepTransfer(ctx, &transferred{
		transfer: t.Transfer, ticket: id, team: desk.Pointer(current), owner: desk.Pointer(desk.Text(ticket, owner)), target: desk.Pointer(target),
	}); err != nil {
		return err
	}
	changes := record.Values{team: desk.OrNil(target)}
	rule, err := ruleOf(ctx)
	if err != nil {
		return err
	}
	if target == "" || rule == "" {
		changes[owner] = nil
	}
	return transferring(ctx, id, changes)
}

func value(text *string) any {
	if text == nil {
		return nil
	}
	return *text
}

func (t *transferEvent) restore(ctx context.Context, id string, ticket record.Values, made *transferred) error {
	if made == nil {
		return keepTransfer(ctx, &transferred{transfer: t.Transfer, ticket: id, undone: true})
	}
	if made.undone {
		return nil
	}
	if desk.Text(ticket, team) == written(made.target) {
		if err := transferring(ctx, id, record.Values{team: value(made.team), owner: value(made.owner)}); err != nil {
			return err
		}
	}
	return undoTransfer(ctx, t.Transfer, id)
}

func reconcileTasks(ctx context.Context, event *change.Event) error {
	id := event.Record.ID
	ticket, err := desk.Load(ctx, tickets.Ticket, id)
	if err != nil || ticket == nil {
		return err
	}
	stage, _, err := desk.StageOf(ctx, id)
	if err != nil {
		return err
	}
	chosen, responsible := desk.ID(ticket, service), desk.Text(ticket, owner)
	if stage != nil && stage.Kind == workflow.Canceled {
		chosen = ""
	}
	links, err := taskLinks(ctx, id)
	if err != nil {
		return err
	}
	if err := settleTasks(ctx, links, chosen, responsible); err != nil || chosen == "" {
		return err
	}
	offered, err := desk.ServiceOf(ctx, chosen)
	if err != nil || offered == nil {
		return err
	}
	for _, template := range offered.Templates() {
		if !slices.ContainsFunc(links, func(link taskLink) bool { return link.service == chosen && link.key == template.Key }) {
			if err := createTask(ctx, id, chosen, responsible, &template); err != nil {
				return err
			}
		}
	}
	return nil
}

func settleTasks(ctx context.Context, links []taskLink, chosen, responsible string) error {
	var ids []string
	from := map[string]string{}
	for _, link := range links {
		if link.task != nil {
			ids = append(ids, *link.task)
			from[*link.task] = link.service
		}
	}
	found, err := desk.LoadAll(ctx, crm.Activity, ids)
	if err != nil {
		return err
	}
	for _, task := range found {
		id := desk.Text(task, "id")
		if desk.Text(task, "status") != "open" {
			continue
		}
		var changes record.Values
		switch {
		case from[id] != chosen:
			changes = record.Values{"status": "canceled"}
		case responsible != "" && desk.Text(task, owner) == "":
			changes = record.Values{owner: responsible}
		default:
			continue
		}
		if err := desk.Change(ctx, crm.Activity, id, changes); err != nil {
			return err
		}
	}
	return nil
}

func createTask(ctx context.Context, ticket, chosen, responsible string, template *services.Task) error {
	if _, enabled, err := module.EnabledEntity(ctx, crm.Activity); err != nil || !enabled {
		return err
	}
	link := &taskLink{service: chosen, key: template.Key, forAI: template.ForAI}
	if reserved, err := reserveTask(ctx, ticket, link); err != nil || !reserved {
		return err
	}
	kind := tickets.Ticket
	draft := &tasks.Draft{NewTask: tasks.NewTask{Title: template.Title, OwnerID: desk.Pointer(responsible), RecordType: &kind, RecordID: &ticket}}
	if template.DueInDays != nil {
		due := clock.Text(clock.Now().AddDate(0, 0, *template.DueInDays))
		draft.DueAt = &due
	}
	id, failure := tasks.Create(ctx, draft)
	if failure == nil {
		link.task = &id
	}
	if err := settleTask(ctx, ticket, link); err != nil {
		return err
	}
	return failure
}
