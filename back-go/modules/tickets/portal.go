package tickets

import (
	"context"
	"encoding/json"

	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/contracts/portal"
	"aphel/contracts/services"
	"aphel/contracts/tickets"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/record"
	"aphel/sitepack"
)

const (
	requestsKey    = "requests"
	codeInvalidAsk = "ticket_portal_invalid_request"
	mostRequests   = 50
	requestsOrder  = 20
	notOffered     = "choose one of the services"
)

var (
	requestsIcon = "message"
	requests     = &portal.Section{
		Info: portal.Info{
			Key: requestsKey, Label: map[string]string{"pt-BR": "Pedidos", "en": "Requests"}, Roles: []portal.Role{},
			Island: tickets.Key + ":" + requestsKey, Order: requestsOrder, Icon: &requestsIcon,
		},
		Handle: answerPortal,
	}
	islands = sitepack.CoreIslands(tickets.Key, requestsKey)
)

type offeredService struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Required    []string `json:"required_info"`
}

type reply struct {
	Body string      `json:"body"`
	At   clock.Exact `json:"at"`
}

type request struct {
	description
	Replies []reply `json:"replies"`
}

type requestList struct {
	Tickets  []request        `json:"tickets"`
	Services []offeredService `json:"services"`
}

type newRequest struct {
	Subject     *string `json:"subject"`
	Description *string `json:"description"`
	ServiceID   *string `json:"service_id"`
}

func answerPortal(ctx context.Context, call *portal.Call) (any, error) {
	switch {
	case call.Path == "" && call.Method == "GET":
		return listRequests(ctx, call.CompanyID)
	case call.Path == "" && call.Method == "POST":
		return openRequest(ctx, call)
	}
	return nil, fault.New(fault.NotFound, "customer_portal_section_not_found", "route not found")
}

func requestable(ctx context.Context) ([]services.Service, error) {
	serving, err := desk.Serving(ctx, false)
	var open []services.Service
	for _, service := range serving {
		if service.Requestable && !service.Archived {
			open = append(open, service)
		}
	}
	return open, err
}

func repliesTo(ctx context.Context, ticket record.Values) ([]reply, error) {
	replies := []reply{}
	known, found, err := module.Provider[messaging.RecordReplies](ctx)
	requester := desk.ID(ticket, person)
	since, dated := desk.MomentOf(ticket, "created_at")
	if err != nil || !found || requester == "" || !dated {
		return replies, err
	}
	sent, err := known.DeliveredTo(ctx, desk.Ref(desk.ID(ticket, "id")), requester, since)
	for _, one := range sent {
		replies = append(replies, reply{one.Body, clock.Exact{Time: one.At}})
	}
	return replies, err
}

func listRequests(ctx context.Context, company string) (*requestList, error) {
	found, err := newest(ctx, "organization_id", company, mostRequests)
	if err != nil {
		return nil, err
	}
	described, err := describe(ctx, found...)
	if err != nil {
		return nil, err
	}
	list := &requestList{Tickets: make([]request, len(found)), Services: []offeredService{}}
	for index, ticket := range found {
		replies, err := repliesTo(ctx, ticket)
		if err != nil {
			return nil, err
		}
		list.Tickets[index] = request{described[index], replies}
	}
	offered, err := requestable(ctx)
	for _, service := range offered {
		list.Services = append(list.Services, offeredService{service.ID, service.Name, service.Description, append([]string{}, service.Required...)})
	}
	return list, err
}

func invalidRequest(field, problem string) error {
	return desk.Refused(codeInvalidAsk, "invalid request", field, problem)
}

func openRequest(ctx context.Context, call *portal.Call) (*openedTicket, error) {
	var asked newRequest
	if json.Unmarshal(call.Body, &asked) != nil || asked.Subject == nil {
		return nil, invalidRequest("subject", "write a short subject")
	}
	subject, err := validSubject(codeInvalidAsk, "invalid request", *asked.Subject)
	if err != nil {
		return nil, err
	}
	values := record.Values{"subject": subject, "description": detail(asked.Description), "channel": "web", company: call.CompanyID, person: call.PersonID}
	if chosen := written(asked.ServiceID); chosen != "" {
		if values[service], err = chosenService(ctx, chosen); err != nil {
			return nil, err
		}
	}
	_, opened, err := openNumbered(ctx, values)
	return opened, err
}

func chosenService(ctx context.Context, written string) (string, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return "", invalidRequest(service, notOffered)
	}
	offered, err := requestable(ctx)
	if err != nil {
		return "", err
	}
	for index := range offered {
		if offered[index].ID == id {
			return id, nil
		}
	}
	return "", invalidRequest(service, notOffered)
}
