package tickets

import (
	"context"

	"aphel/contracts/tickets"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/query"
	"aphel/record"
)

type description struct {
	Number    any     `json:"number"`
	Subject   any     `json:"subject"`
	Service   *string `json:"service"`
	Stage     *string `json:"stage"`
	Situation *string `json:"situation"`
	Priority  any     `json:"priority"`
	CreatedAt any     `json:"created_at"`
	UpdatedAt any     `json:"updated_at"`
	Resolved  any     `json:"resolved_at"`
}

func newest(ctx context.Context, field, value string, limit int) ([]record.Values, error) {
	entity, _, err := module.EnabledEntity(ctx, tickets.Ticket)
	if err != nil {
		return nil, err
	}
	ids, _, err := query.List(ctx, entity, &query.Query{Filter: query.Where(field, query.Eq, value), Sort: query.ParseSort("-created_at"), Limit: limit})
	if err != nil {
		return nil, err
	}
	return desk.LoadAll(ctx, tickets.Ticket, ids)
}

func describe(ctx context.Context, found ...record.Values) ([]description, error) {
	stages, err := desk.StagesOf(ctx, found...)
	if err != nil {
		return nil, err
	}
	services := map[string]*string{"": nil}
	described := make([]description, len(found))
	for index, ticket := range found {
		chosen := desk.ID(ticket, service)
		name, known := services[chosen]
		if !known {
			offered, err := desk.ServiceOf(ctx, chosen)
			if err != nil {
				return nil, err
			}
			if offered != nil {
				name = &offered.Name
			}
			services[chosen] = name
		}
		one := description{
			Number: ticket["number"], Subject: ticket["subject"], Service: name, Priority: ticket["priority"],
			CreatedAt: ticket["created_at"], UpdatedAt: ticket["updated_at"], Resolved: ticket[resolved],
		}
		if stage, known := stages[desk.ID(ticket, "stage_id")]; known {
			situation := desk.Situation(stage.Kind)
			one.Stage, one.Situation = &stage.Name, &situation
		}
		described[index] = one
	}
	return described, nil
}
