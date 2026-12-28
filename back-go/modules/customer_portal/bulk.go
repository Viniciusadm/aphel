package customer_portal

import (
	"context"
	"log/slog"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/contracts/portal"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/query"
	"aphel/records"
)

const (
	mostInline    = 10
	mostCompanies = 5_000
	companiesPage = 100
	mostPeople    = 100
)

type bulkRequest struct {
	Companies []string `json:"company_ids,default"`
	All       bool     `json:"all_companies,default"`
	Role      string   `json:"role"`
	Invite    bool     `json:"invite,default"`
}

type bulkSummary struct {
	Queued       bool `json:"queued"`
	Companies    int  `json:"companies"`
	Granted      int  `json:"granted"`
	Invited      int  `json:"invited"`
	Already      int  `json:"already"`
	WithoutEmail int  `json:"without_email"`
	Failed       int  `json:"failed"`
}

type bulkPayload struct {
	RequestedBy string      `json:"requested_by"`
	Request     bulkRequest `json:"request"`
}

func (r *bulkRequest) chosen() ([]string, error) {
	invalid := func(message string) error { return fault.New(fault.Validation, codeRequest, message) }
	switch {
	case r.All:
		return nil, nil
	case len(r.Companies) == 0:
		return nil, invalid("choose at least one company or all companies")
	case len(r.Companies) > mostCompanies:
		return nil, invalid("too many companies in one request")
	}
	ids := make([]string, len(r.Companies))
	for index, written := range r.Companies {
		id, valid := clock.ParseID(written)
		if !valid {
			return nil, invalid("invalid company id")
		}
		ids[index] = id
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

func grantMany(ctx context.Context, request *bulkRequest) (*bulkSummary, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	if _, err := checkRole(ctx, request.Role); err != nil {
		return nil, err
	}
	companies, err := request.chosen()
	if err != nil {
		return nil, err
	}
	if !request.All && len(companies) <= mostInline {
		return grantAll(ctx, companies, request)
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	request.Companies = append([]string{}, request.Companies...)
	return &bulkSummary{Queued: true}, inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: bulkJob, Payload: bulkPayload{scope.UserID, *request}})
		return err
	})
}

func everyCompany(ctx context.Context) ([]string, error) {
	var ids []string
	for {
		page, _, err := records.Rows(ctx, organizations.Record, &query.Query{Offset: len(ids), Limit: companiesPage})
		if err != nil {
			return nil, err
		}
		for _, item := range page {
			ids = append(ids, written(item, "id"))
		}
		if len(page) < companiesPage || len(ids) >= mostCompanies {
			return ids, nil
		}
	}
}

func grantAll(ctx context.Context, companies []string, request *bulkRequest) (*bulkSummary, error) {
	anonymous := change.From(ctx)
	anonymous.IP = nil
	ctx = change.With(ctx, anonymous)
	if request.All {
		found, err := everyCompany(ctx)
		if err != nil {
			return nil, err
		}
		companies = found
	}
	summary := &bulkSummary{Companies: len(companies)}
	for _, company := range companies {
		if err := summary.grantCompany(ctx, company, request); err != nil {
			return nil, err
		}
	}
	return summary, nil
}

func (s *bulkSummary) grantCompany(ctx context.Context, company string, request *bulkRequest) error {
	linked, _, err := records.Rows(ctx, people.Record, &query.Query{Filter: query.Where("company_id", query.Eq, company), Limit: mostPeople})
	if err != nil {
		slog.WarnContext(ctx, "could not list the people of a company", "company", company, "error", err)
		s.Failed++
		return nil
	}
	ids := make([]string, len(linked))
	for index, person := range linked {
		ids[index] = written(person, "id")
	}
	reached, err := peopleWithAccess(ctx, company, ids)
	if err != nil {
		return err
	}
	for index, person := range linked {
		switch {
		case slices.Contains(reached, ids[index]):
			s.Already++
		case written(person, "email") == "":
			s.WithoutEmail++
		default:
			s.grantPerson(ctx, ids[index], company, request)
		}
	}
	return nil
}

func (s *bulkSummary) grantPerson(ctx context.Context, person, company string, request *bulkRequest) {
	row, err := give(ctx, person, company, request.Role)
	if err != nil {
		slog.WarnContext(ctx, "could not grant customer area access", "person", person, "company", company, "error", err)
		s.Failed++
		return
	}
	s.Granted++
	if !request.Invite {
		return
	}
	if err := row.invite(ctx); err != nil {
		slog.WarnContext(ctx, "could not send the customer area invitation", "person", person, "error", err)
		s.Failed++
		return
	}
	s.Invited++
}

func grantInBackground(ctx context.Context, job jobs.Reserved) error {
	var asked bulkPayload
	if err := job.Read(&asked); err != nil {
		return err
	}
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	scope, err := app.LoadScope(ctx, asked.RequestedBy)
	if err != nil {
		return err
	}
	if scope == nil || !slices.Contains(scope.Modules, portal.Key) {
		slog.WarnContext(ctx, "the user who asked for bulk access can no longer act", "user", asked.RequestedBy)
		return nil
	}
	ctx = access.With(ctx, scope)
	if err := scope.Require(canManage); err != nil {
		return err
	}
	companies, err := asked.Request.chosen()
	if err != nil {
		return err
	}
	summary, err := grantAll(ctx, companies, &asked.Request)
	if err != nil {
		return err
	}
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return change.Publish(ctx, tx, change.Mutation{Type: eventBulk, Payload: map[string]any{
			"requested_by": asked.RequestedBy, "role": asked.Request.Role, "summary": summary,
		}})
	})
}
