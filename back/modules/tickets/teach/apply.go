package teach

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/agents"
	"aphel/contracts/aiknowledge"
	"aphel/contracts/services"
	"aphel/contracts/tickets"
	"aphel/database"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/dialogue"
	"aphel/record"
)

const (
	teacher       = "ai_teach"
	publishReason = "Written with the AI from a ticket"
)

type result struct {
	Service string  `json:"service_id"`
	Created bool    `json:"service_created"`
	Article *string `json:"article_id"`
}

func joined(items []string) any { return desk.OrNil(strings.Join(dialogue.Tidy(items), "\n")) }

func (d *serviceDraft) values(responsible *team, audience string) record.Values {
	d.usual()
	values := record.Values{
		"name": strings.TrimSpace(d.Name), "description": desk.OrNil(d.Description), "ai_instructions": desk.OrNil(d.Instructions), "team_id": nil,
		"default_priority": d.Priority, "execution_mode": d.Execution, "required_info": joined(d.Required), "task_templates": joined(d.Tasks),
		"customer_requestable": false, "audience": audience,
	}
	if responsible != nil {
		values["team_id"] = responsible.ID
	}
	return values
}

type lesson struct {
	proposal   *proposal
	ticket     change.Ref
	audience   string
	existing   *services.Service
	team       *team
	procedures *aiknowledge.Procedures
}

func apply(ctx context.Context, id string, drafted *proposal) (*result, error) {
	ticket, err := ticketOf(ctx, id)
	if err != nil {
		return nil, err
	}
	taught := &lesson{proposal: drafted, ticket: desk.Ref(desk.ID(ticket, "id")), audience: services.ForCustomers}
	if desk.IsInternal(ticket) {
		taught.audience = services.ForStaff
	}
	if taught.existing, err = existing(ctx, drafted.ExistingID); err != nil {
		return nil, err
	}
	if taught.existing == nil && strings.TrimSpace(drafted.Service.Name) == "" {
		return nil, desk.Refused(codeInvalid, "invalid AI teaching request", "service.name", "give the service a name")
	}
	known, err := teams(ctx)
	if err != nil {
		return nil, err
	}
	taught.team = named(known, strings.TrimSpace(drafted.Service.TeamID))
	if strings.TrimSpace(drafted.Article.Title) != "" {
		if taught.procedures, err = aiknowledge.FindProcedures(ctx); err != nil {
			return nil, err
		}
	}
	saved := &result{}
	if err := desk.Saving(ctx, func(ctx context.Context, tx *database.Tx) error { return taught.save(ctx, tx, saved) }); err != nil {
		return nil, err
	}
	return saved, desk.Change(ctx, tickets.Ticket, taught.ticket.ID, record.Values{"service_id": saved.Service})
}

func (l *lesson) save(ctx context.Context, tx *database.Tx, saved *result) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	elevated := access.With(ctx, access.System().ActingAs(teacher, scope.UserID))
	if err := l.saveService(elevated, tx, saved); err != nil {
		return err
	}
	if l.procedures != nil {
		draft := &aiknowledge.Draft{Title: l.proposal.Article.Title, Summary: l.proposal.Article.Summary, Body: l.proposal.Article.Body}
		if l.team != nil {
			draft.TeamID = &l.team.ID
		}
		article, err := l.procedures.Publish(elevated, tx, draft, publishReason)
		if err != nil {
			return err
		}
		saved.Article = &article
	}
	return change.Publish(ctx, tx, change.Mutation{Type: agents.ResumeRequested, Record: &l.ticket, Payload: map[string]any{"reason": "taught"}})
}

func (l *lesson) saveService(ctx context.Context, tx *database.Tx, saved *result) (err error) {
	if l.existing == nil {
		saved.Created = true
		saved.Service, err = desk.MakeIn(ctx, tx, services.Type, l.proposal.Service.values(l.team, l.audience))
		return err
	}
	saved.Service = l.existing.ID
	extra := strings.TrimSpace(l.proposal.Service.Instructions)
	if extra == "" {
		return nil
	}
	if l.existing.Instructions != nil {
		if current := strings.TrimSpace(*l.existing.Instructions); current != "" {
			extra = current + "\n" + extra
		}
	}
	return desk.ChangeIn(ctx, tx, services.Type, l.existing.ID, record.Values{"ai_instructions": extra})
}
