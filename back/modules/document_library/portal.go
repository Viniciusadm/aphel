package document_library

import (
	"context"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/contracts/portal"
	"aphel/contracts/services"
	"aphel/contracts/tickets"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/document_library/reading"
	"aphel/organization"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	portalIsland   = "documents"
	portalOrder    = 10
	longestNote    = 2000
	longestSubject = 200

	codePortalMissing     = "library_document_not_found"
	codePortalInvalid     = "library_portal_invalid_request"
	codePortalUnavailable = "library_portal_requests_unavailable"
)

var (
	portalIcon    = "file"
	portalSection = &portal.Section{
		Info: portal.Info{
			Key: "documents", Label: map[string]string{"pt-BR": "Documentos", "en": "Documents"}, Roles: []portal.Role{},
			Island: key + ":" + portalIsland, Order: portalOrder, Icon: &portalIcon,
		},
		Handle: answerPortal,
	}
)

type portalDocument struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	Period    *clock.Day `json:"period"`
	IssuedOn  *clock.Day `json:"issued_on"`
	ExpiresOn *clock.Day `json:"expires_on"`
}

type portalKind struct {
	Key         string           `json:"key"`
	Name        string           `json:"name"`
	Documents   []portalDocument `json:"documents"`
	Requestable bool             `json:"requestable"`
}

type portalGroup struct {
	Name  string       `json:"name"`
	Kinds []portalKind `json:"types"`
}

type portalList struct {
	Groups     []portalGroup `json:"groups"`
	CanRequest bool          `json:"can_request"`
}

type portalRequest struct {
	Kind string  `json:"type_key"`
	Note *string `json:"note"`
}

type portalTicket struct {
	Number  any    `json:"number"`
	Subject string `json:"subject"`
}

func answerPortal(ctx context.Context, call *portal.Call) (any, error) {
	id, downloads := strings.CutPrefix(call.Path, "download/")
	switch {
	case call.Method == "GET" && call.Path == "":
		return listForCustomer(ctx, call)
	case call.Method == "POST" && call.Path == "request":
		return requestDocument(ctx, call)
	case call.Method == "GET" && downloads:
		return downloadForCustomer(ctx, call, id)
	}
	return nil, fault.New(fault.NotFound, "customer_portal_section_not_found", "route not found")
}

func visibleTo(kind *reading.Kind, role string) bool {
	return role == portal.AdminRole || len(kind.PortalRoles) == 0 || slices.Contains(kind.PortalRoles, role)
}

func offeredTo(ctx context.Context, call *portal.Call) ([]reading.Kind, error) {
	return ownKinds(ctx, func(kind *reading.Kind) bool {
		return kind.Keeps(organizations.Record) && visibleTo(kind, call.Role)
	})
}

func listForCustomer(ctx context.Context, call *portal.Call) (*portalList, error) {
	kinds, err := offeredTo(ctx, call)
	if err != nil {
		return nil, err
	}
	documents, err := documentsOf(ctx, organizations.Record, call.CompanyID)
	if err != nil {
		return nil, err
	}
	kept := map[string][]portalDocument{}
	for index := range documents {
		if one := &documents[index]; one.current() {
			kept[one.KindID] = append(kept[one.KindID], portalDocument{one.ID, one.Name, one.Status, one.Period, one.IssuedOn, one.ExpiresOn})
		}
	}
	list := &portalList{Groups: []portalGroup{}}
	for index := range kinds {
		kind := &kinds[index]
		at := slices.IndexFunc(list.Groups, func(group portalGroup) bool { return group.Name == kind.Group })
		if at < 0 {
			at = len(list.Groups)
			list.Groups = append(list.Groups, portalGroup{Name: kind.Group})
		}
		list.Groups[at].Kinds = append(list.Groups[at].Kinds, portalKind{kind.Key, kind.Name, append([]portalDocument{}, kept[kind.ID]...), true})
	}
	_, list.CanRequest, err = module.EnabledEntity(ctx, tickets.Ticket)
	return list, err
}

func (d *document) current() bool { return d.Status == statusValid || d.Status == statusExpired }

func downloadForCustomer(ctx context.Context, call *portal.Call, path string) (*portal.File, error) {
	missing := func() error { return fault.New(fault.NotFound, codePortalMissing, "documento não encontrado") }
	id, err := identified(path, missing)
	if err != nil {
		return nil, err
	}
	kept, err := findDocument(ctx, id)
	if err != nil {
		return nil, err
	}
	if kept == nil || kept.RecordType != organizations.Record || kept.RecordID != call.CompanyID || !kept.current() {
		return nil, missing()
	}
	kind, err := findKind(ctx, kept.KindID)
	if err != nil {
		return nil, err
	}
	if kind == nil || !visibleTo(kind, call.Role) {
		return nil, missing()
	}
	file, err := contentOf(ctx, kept.FileID, kept.Name)
	if err != nil {
		return nil, err
	}
	circumstances := change.From(ctx)
	circumstances.IP = call.IP
	err = kept.delivered(change.With(ctx, circumstances), customerName(personName(ctx, call)), call.IP, map[string]any{
		"customer_id": call.CustomerID, "person_id": call.PersonID, "channel": portal.Key,
	})
	return &portal.File{Type: file.kind, Name: file.name, Content: file.content}, err
}

func personName(ctx context.Context, call *portal.Call) string {
	entity, enabled, err := module.EnabledEntity(ctx, people.Record)
	if err == nil && enabled {
		person, err := records.Load(ctx, entity, call.PersonID)
		if name, named := person["name"].(string); err == nil && named {
			return name
		}
	}
	return call.CustomerID
}

func openRequest(ctx context.Context, company, subject string) (record.Values, error) {
	wanted := query.And(
		*query.Where("organization_id", query.Eq, company), *query.Where("subject", query.Eq, subject),
		*query.Where("resolved_at", query.IsEmpty, nil), *query.Where("closed_at", query.IsEmpty, nil),
	)
	open, _, err := records.Rows(ctx, tickets.Ticket, &query.Query{Filter: wanted, Archived: query.WithoutArchived, Limit: 1})
	if err != nil || len(open) == 0 {
		return nil, err
	}
	return open[0], nil
}

func assigneeIn(company record.Values, field *string) string {
	if field != nil {
		custom, _ := company["custom"].(map[string]any)
		for _, value := range []any{company[*field], custom[*field]} {
			if written, _ := value.(string); written != "" {
				return written
			}
		}
	}
	owner, _ := company["owner_id"].(string)
	return owner
}

func serviceNamed(ctx context.Context, name *string) (string, error) {
	catalog, found, err := module.Provider[services.Catalog](ctx)
	if name == nil || err != nil || !found {
		return "", err
	}
	active, err := catalog.Active(ctx)
	for _, service := range active {
		if !service.Archived && strings.ToLower(strings.TrimSpace(service.Name)) == strings.ToLower(strings.TrimSpace(*name)) {
			return service.ID, nil
		}
	}
	return "", err
}

func (r *portalRequest) values(ctx context.Context, call *portal.Call, kind *reading.Kind, subject string) (record.Values, error) {
	values := record.Values{"subject": subject, "description": nil, "channel": "web", "organization_id": call.CompanyID, "requester_id": call.PersonID}
	if r.Note != nil {
		if note := text.Cut(strings.TrimSpace(*r.Note), longestNote); note != "" {
			values["description"] = note
		}
	}
	entity, enabled, err := module.EnabledEntity(ctx, organizations.Record)
	if err != nil {
		return nil, err
	}
	if enabled {
		company, err := records.Load(ctx, entity, call.CompanyID)
		if err != nil {
			return nil, err
		}
		if user := assigneeIn(company, kind.Assignee); user != "" {
			values["owner_id"] = user
		}
	}
	service, err := serviceNamed(ctx, kind.Service)
	if service != "" {
		values["service_id"] = service
	}
	return values, err
}

func requestDocument(ctx context.Context, call *portal.Call) (*portalTicket, error) {
	ticket, enabled, err := module.EnabledEntity(ctx, tickets.Ticket)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, fault.New(fault.Unavailable, codePortalUnavailable, "pedidos de documento não estão disponíveis")
	}
	invalid := func() error {
		return refusedField(codePortalInvalid, "invalid request", "type_key", "choose the document")
	}
	var asked portalRequest
	if payload.Decode(call.Body, &asked) != nil {
		return nil, invalid()
	}
	kinds, err := offeredTo(ctx, call)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(kinds, func(kind reading.Kind) bool { return kind.Key == asked.Kind })
	if at < 0 {
		return nil, invalid()
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	prefix := "Document request"
	if strings.HasPrefix(profile.Locale, "pt") {
		prefix = "Pedido de documento"
	}
	subject := text.Cut(prefix+": "+kinds[at].Name, longestSubject)
	open, err := openRequest(ctx, call.CompanyID, subject)
	if err != nil || open != nil {
		return &portalTicket{open["number"], subject}, err
	}
	values, err := asked.values(ctx, call, &kinds[at], subject)
	if err != nil {
		return nil, err
	}
	input, err := records.InputFrom(values)
	if err != nil {
		return nil, err
	}
	id, err := records.Create(ctx, ticket, input)
	if err != nil {
		return nil, err
	}
	made, err := records.Load(ctx, ticket, id)
	return &portalTicket{made["number"], subject}, err
}
