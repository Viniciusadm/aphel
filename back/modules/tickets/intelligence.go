package tickets

import (
	"context"
	"fmt"
	"strings"

	"aphel/access"
	"aphel/contracts/agents"
	"aphel/contracts/ai"
	"aphel/contracts/aifields"
	"aphel/contracts/aiknowledge"
	"aphel/contracts/crm"
	"aphel/contracts/services"
	"aphel/contracts/tickets"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/triage"
	directory "aphel/party"
	"aphel/query"
	"aphel/record"
)

const (
	mostChildren = 20
	reviewPath   = "/ai-review?tab=separated"
)

var (
	contextSource = &ai.ContextSource{Key: tickets.Ticket, Applies: func(kind string) bool { return kind == tickets.Ticket }, Sections: sections}
	modeSource    = &agents.ModeSource{Type: tickets.Ticket, Mode: modeOf, Origin: originOf}
	fieldScope    = &aifields.Scope{Type: tickets.Ticket, Reach: fieldReach}
	senderRules   = &aiknowledge.Source{Items: senderItems}

	fieldRules = []any{
		classified(service, aifields.Classify, 75, "The service the request is about. Use each service's description and instructions; when the request mixes several, pick the main one."),
		classified("priority", aifields.Classify, 70, "How urgent the request is from what was written: urgent only when work is stopped or there is a deadline today; low when the requester says there is no hurry."),
		classified(team, aifields.Classify, 75, "The team that should handle the request: the team responsible for the chosen service, or the team whose name best fits when no service fits."),
		classified(person, aifields.Identify, 90, "The person who wrote the request, found by a personal document number, email or phone written in the text."),
		classified(company, aifields.Identify, 90, "The company the request is for, found by its company document number written in the text."),
	}
)

func classified(field string, kind aifields.Kind, threshold int, instructions string) aifields.Default {
	return aifields.Default{Type: tickets.Ticket, Field: field, Kind: kind, Threshold: threshold, Instructions: instructions}
}

type portrait struct {
	request *ai.ContextRequest
	sources []ai.Source
}

func project(values record.Values, keys ...string) map[string]any {
	kept := map[string]any{}
	for _, key := range keys {
		if value, known := values[key]; known {
			kept[key] = value
		}
	}
	return kept
}

func (p *portrait) related(ctx context.Context, kind, id string, keys ...string) (any, error) {
	if id == "" {
		return nil, nil
	}
	found, err := desk.Load(ctx, kind, id)
	if err != nil || found == nil {
		return nil, nil
	}
	cleaned, err := p.request.Clean(ctx, kind, project(found, keys...))
	if err != nil {
		return nil, err
	}
	if shown, ok := cleaned.(map[string]any); ok && len(shown) > 0 {
		shown["id"] = id
		p.source(kind, found)
	}
	return cleaned, nil
}

func (p *portrait) source(kind string, values record.Values) {
	if source, valid := ai.SourceOf(kind, values); valid {
		p.sources = append(p.sources, source)
	}
}

type serviceCard struct {
	Name         string   `json:"name"`
	Description  *string  `json:"description"`
	Required     []string `json:"required_information"`
	Instructions *string  `json:"instructions"`
	Execution    string   `json:"execution_mode"`
}

func (p *portrait) service(ctx context.Context) (any, error) {
	found, err := desk.ServiceOf(ctx, desk.ID(p.request.Values, service))
	if err != nil || found == nil {
		return nil, err
	}
	p.sources = append(p.sources, ai.Source{Type: services.Type, ID: found.ID, Label: &found.Name})
	return serviceCard{found.Name, found.Description, append([]string{}, found.Required...), found.Instructions, found.Execution}, nil
}

func (p *portrait) children(ctx context.Context) (any, error) {
	entity, _, err := module.EnabledEntity(ctx, tickets.Ticket)
	if err != nil {
		return nil, err
	}
	ids, _, err := query.List(ctx, entity, &query.Query{Filter: query.Where(parent, query.Eq, p.request.ID), Limit: mostChildren})
	if err != nil {
		return nil, err
	}
	found, err := desk.LoadAll(ctx, tickets.Ticket, ids)
	if err != nil {
		return nil, err
	}
	stages, err := desk.StagesOf(ctx, found...)
	if err != nil {
		return nil, err
	}
	children := make([]any, len(found))
	for index, child := range found {
		p.source(tickets.Ticket, child)
		if children[index], err = p.request.Clean(ctx, tickets.Ticket, project(child, "number", "subject", "priority")); err != nil {
			return nil, err
		}
		if shown, ok := children[index].(map[string]any); ok {
			shown["stage"] = nil
			if stage, known := stages[desk.ID(child, "stage_id")]; known {
				shown["stage"] = stage.Name
			}
		}
	}
	return children, nil
}

func sections(ctx context.Context, request *ai.ContextRequest) ([]ai.Section, error) {
	shown := &portrait{request: request}
	found := []ai.Section{{Key: "service"}, {Key: "requester"}, {Key: "requester_organization"}, {Key: "parent_ticket"}, {Key: "subtickets"}}
	for index, read := range []func() (any, error){
		func() (any, error) { return shown.service(ctx) },
		func() (any, error) {
			return shown.related(ctx, crm.Contact, desk.ID(request.Values, person), "name", "job_title")
		},
		func() (any, error) { return shown.related(ctx, crm.Company, desk.ID(request.Values, company), "name") },
		func() (any, error) {
			return shown.related(ctx, tickets.Ticket, desk.ID(request.Values, parent), "number", "subject")
		},
		func() (any, error) { return shown.children(ctx) },
	} {
		data, err := read()
		if err != nil {
			return nil, err
		}
		found[index].Data = data
	}
	found[len(found)-1].Sources = shown.sources
	return found, nil
}

func modeOf(ctx context.Context, ticket record.Values) (agents.Mode, error) {
	chosen, err := desk.ServiceOf(ctx, desk.ID(ticket, service))
	if err != nil || chosen == nil {
		return "", err
	}
	mode := agents.Mode(chosen.Execution)
	if mode != agents.Autonomous {
		return mode, nil
	}
	if desk.ExpectsNoReply(ticket) {
		return agents.Assisted, nil
	}
	belongs, err := requesterBelongs(ctx, ticket)
	if !belongs {
		mode = agents.Assisted
	}
	return mode, err
}

func originOf(ctx context.Context, ticket record.Values) (string, error) {
	chosen, err := desk.ServiceOf(ctx, desk.ID(ticket, service))
	if err != nil || chosen == nil {
		return "", err
	}
	return chosen.Name, nil
}

func fieldReach(ctx context.Context, ticket record.Values, field string) (aifields.Reach, error) {
	internal, closed := desk.IsInternal(ticket), aifields.Reach{Skip: true}
	switch {
	case (field == person || field == company) && internal:
		return closed, nil
	case field == person && ticket["sender"] != nil && ticket["sender"] != "":
		return closed, nil
	case field == company && desk.ID(ticket, person) != "":
		own, err := directory.CompaniesOf(ctx, desk.ID(ticket, person))
		return aifields.Reach{Skip: len(own) > 0}, err
	case field == service:
		return servingOnly(ctx, internal)
	}
	return aifields.Reach{}, nil
}

func servingOnly(ctx context.Context, internal bool) (aifields.Reach, error) {
	catalog, err := desk.Catalog(ctx)
	if err != nil || catalog == nil {
		return aifields.Reach{}, err
	}
	serving, err := desk.Serving(ctx, internal)
	only := make([]string, len(serving))
	for index := range serving {
		only[index] = serving[index].ID
	}
	return aifields.Reach{Only: only, Narrowed: true}, err
}

func senderItems(ctx context.Context, _ int) ([]aiknowledge.Item, error) {
	scope, err := access.From(ctx)
	if err != nil || !scope.Has(tickets.Triage) {
		return nil, err
	}
	locale, err := desk.Locale(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := triage.SenderRules(ctx)
	if err != nil {
		return nil, err
	}
	var items []aiknowledge.Item
	path := reviewPath
	for _, list := range []struct {
		key, portuguese, english string
		patterns                 []string
	}{{"block", "Remetentes bloqueados", "Blocked senders", rules.Blocked}, {"allow", "Remetentes liberados", "Allowed senders", rules.Allowed}} {
		if len(list.patterns) == 0 {
			continue
		}
		title := list.english
		if strings.HasPrefix(strings.ToLower(locale), "pt") {
			title = list.portuguese
		}
		items = append(items, aiknowledge.Item{
			Kind: aiknowledge.Rule, Origin: "senders", ID: "senders_" + list.key, Title: fmt.Sprintf("%s (%d)", title, len(list.patterns)),
			Text: strings.Join(list.patterns, ", "), Path: &path,
		})
	}
	return items, nil
}
