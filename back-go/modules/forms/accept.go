package forms

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/assignment"
	"aphel/contracts/crm"
	"aphel/contracts/leads"
	"aphel/contracts/people"
	"aphel/contracts/tagging"
	"aphel/database"
	"aphel/fault"
	"aphel/native"
	"aphel/payload"
	"aphel/query"
	"aphel/records"
	"aphel/tenant"
)

const (
	codeOwner        = "lead_form_owner_unavailable"
	codeFailed       = "lead_form_submission_failed"
	codeTag          = "lead_form_tag_failed"
	codeDeal         = "lead_form_deal_failed"
	codeDistribution = "lead_form_distribution_failed"
)

type warning struct {
	code    string
	message string
}

type accepting struct {
	*form
	ctx      context.Context
	row      *submission
	values   map[string]any
	targets  []target
	contact  map[string]any
	owner    *string
	warnings []warning
}

func (a *accepting) warn(code string, message string) {
	a.warnings = append(a.warnings, warning{code, message})
}

func (a *accepting) target(name string) *target {
	place := slices.IndexFunc(a.targets, func(known target) bool { return known.Key == name })
	if place < 0 {
		return nil
	}
	return &a.targets[place]
}

func converted(value any, kind string) any {
	switch kind {
	case "checkbox":
		flag, _ := value.(bool)
		return flag
	case "number", "currency":
		text := strings.TrimSpace(strings.ReplaceAll(shownText(value), ",", "."))
		number, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsInf(number, 0) || math.IsNaN(number) || strings.ContainsAny(text, "xX") {
			return nil
		}
		return number
	}
	return shownText(value)
}

func (a *accepting) fill() {
	a.contact = map[string]any{}
	name := ""
	for _, field := range a.Definition.Fields {
		value, given := a.values[field.Key]
		if field.Target == nil || !given {
			continue
		}
		if *field.Target == fullName {
			name = shownText(value)
			continue
		}
		if known := a.target(*field.Target); known != nil {
			if value := converted(value, known.Type); value != nil {
				a.contact[known.Key] = value
			}
		}
	}
	first, last := strings.TrimSpace(name), ""
	if at := strings.IndexFunc(first, unicode.IsSpace); at >= 0 {
		first, last = first[:at], strings.TrimSpace(first[at:])
	}
	a.usually("first_name", first)
	a.usually("last_name", last)
	if a.target("source") != nil {
		a.usually("source", textOr(a.Definition.Source, ""))
	}
	if a.target(leads.LifecycleStageField) != nil {
		a.usually(leads.LifecycleStageField, leads.LeadStage)
	}
}

func (a *accepting) usually(name, value string) {
	if _, given := a.contact[name]; !given && value != "" {
		a.contact[name] = value
	}
}

func (a *accepting) existing() *string {
	if !a.Definition.Dedupe {
		return nil
	}
	place := slices.IndexFunc(a.Definition.Fields, func(field formField) bool { return field.Target != nil && *field.Target == "email" })
	if place < 0 {
		return nil
	}
	email, _ := a.values[a.Definition.Fields[place].Key].(string)
	entity, err := native.EntityOf(a.ctx, people.Record)
	if email == "" || err != nil {
		return nil
	}
	found, _, err := query.List(a.ctx, entity, &query.Query{Filter: query.Where("email", query.Eq, email), Limit: 1})
	if err != nil || len(found) == 0 {
		return nil
	}
	return &found[0]
}

func (a *accepting) distribute() {
	if a.Definition.OwnerID != nil {
		a.owner = new(string(*a.Definition.OwnerID))
	}
	if a.Definition.Rule == nil {
		return
	}
	selector, err := assignment.SelectorOf(a.ctx)
	if err != nil {
		a.warn(codeDistribution, cut(err.Error(), mostError))
		return
	}
	if selector == nil {
		a.warn(codeDistribution, "the lead distribution module is disabled")
		return
	}
	user, err := selector.Select(a.ctx, *a.Definition.Rule, people.Record, a.contact, "lead_form", key+":"+a.row.ID)
	switch {
	case err != nil:
		a.warn(codeDistribution, cut(err.Error(), mostError))
	case user == nil:
		a.warn(codeDistribution, "no member of the lead distribution rule was available")
	default:
		a.owner = user
	}
}

func made(ctx context.Context, kind string, values map[string]any) (string, error) {
	entity, err := native.EntityOf(ctx, kind)
	if err != nil {
		return "", err
	}
	written, err := payload.Encode(values)
	if err != nil {
		return "", err
	}
	input, err := records.ReadBody(entity, written)
	if err != nil {
		return "", err
	}
	return records.Create(ctx, entity, input)
}

func (a *accepting) createContact() (string, error) {
	body, custom := map[string]any{}, map[string]any{}
	for name, value := range a.contact {
		if known := a.target(name); known != nil && known.Custom {
			custom[name] = value
		} else {
			body[name] = value
		}
	}
	if len(custom) > 0 {
		body["custom_fields"] = custom
	}
	return made(a.ctx, people.Record, body)
}

func (a *accepting) dealValues(contact string) map[string]any {
	wanted := a.Definition.Deal
	values := map[string]any{
		"title": a.title(wanted.Title, a.values), "pipeline_id": wanted.PipelineID, "stage_id": wanted.StageID, "contact_id": contact,
	}
	for name, value := range map[string]*string{"owner_id": a.owner, "amount": wanted.Amount, "source": a.Definition.Source} {
		if value != nil {
			values[name] = *value
		}
	}
	return values
}

func (a *accepting) createDeal(contact string) (*string, error) {
	if a.Definition.Deal == nil {
		return nil, nil
	}
	entity, err := native.EntityOf(a.ctx, people.Record)
	if err != nil {
		return nil, err
	}
	shown, err := records.Load(a.ctx, entity, contact)
	if err != nil {
		return nil, err
	}
	lead, err := leads.FromRecord(shown)
	if err != nil {
		return nil, err
	}
	conversion := &leads.Conversion{Lead: lead, Deal: a.dealValues(contact)}
	if err := a.enrich(conversion); err != nil {
		return nil, err
	}
	if conversion.Company != nil && lead.CompanyID() == "" {
		company, err := made(a.ctx, crm.Company, conversion.Company)
		if err != nil {
			return nil, err
		}
		conversion.Deal["company_id"] = company
	}
	deal, err := made(a.ctx, crm.Deal, conversion.Deal)
	if err != nil {
		return nil, err
	}
	return &deal, nil
}

func (a *accepting) enrich(conversion *leads.Conversion) error {
	used, err := leads.Converting.Used(a.ctx)
	if err != nil || !used {
		return err
	}
	db, err := tenant.DB(a.ctx)
	if err != nil {
		return err
	}
	return db.Transaction(a.ctx, func(ctx context.Context, tx *database.Tx) error { return leads.Converting.Run(a.ctx, tx, conversion) })
}

func (f *form) refusal(err error) error {
	var problems fault.Problems
	for _, known := range fault.From(err).Fields {
		place := slices.IndexFunc(f.Definition.Fields, func(field formField) bool {
			return field.Target != nil && (known.Field == *field.Target || strings.HasSuffix(known.Field, "."+*field.Target))
		})
		if place >= 0 {
			problems.Check(f.Definition.Fields[place].Key, "valor não aceito")
		}
	}
	if len(problems) == 0 {
		return fault.New(fault.Unavailable, codeFailed, "não foi possível registrar o envio agora; tente novamente mais tarde")
	}
	return coded(codeSubmission, reviseFields, problems)
}

func (f *form) actingContext(ctx context.Context) (context.Context, error) {
	scope, err := scopeOf(ctx, f.actor())
	if err != nil || scope == nil || !scope.Has(crm.CreateContacts) || f.Definition.Deal != nil && !scope.Has(crm.CreateDeals) {
		return nil, err
	}
	return access.With(ctx, scope), nil
}

func (s *submission) fail(ctx context.Context, code, message string) error {
	s.Status, s.ErrorCode, s.ErrorMessage = failed, &code, new(cut(message, mostError))
	return keepSubmission(ctx, s)
}

func (f *form) accept(ctx context.Context, row *submission, values map[string]any) error {
	acting, err := f.actingContext(ctx)
	if err != nil {
		return err
	}
	if acting == nil {
		if err := row.fail(ctx, codeOwner, "the acting user "+f.actor()+" is no longer a member or lost the permission to create people or deals"); err != nil {
			return err
		}
		return fault.New(fault.Unavailable, codeOwner, "este formulário não está aceitando envios no momento")
	}
	a := &accepting{form: f, ctx: acting, row: row, values: values}
	if a.targets, err = contactFields(acting); err != nil {
		return err
	}
	row.ContactID = a.existing()
	row.ContactCreated = row.ContactID == nil
	a.fill()
	if row.ContactCreated || f.Definition.Deal != nil {
		a.distribute()
	}
	if row.ContactCreated {
		if a.owner != nil {
			a.contact["owner_id"] = *a.owner
		}
		contact, err := a.createContact()
		if err != nil {
			row.ContactCreated = false
			if err := row.fail(ctx, fault.From(err).CodeName(), err.Error()); err != nil {
				return err
			}
			return f.refusal(err)
		}
		row.ContactID = &contact
	}
	if tag := f.Definition.TagID; tag != nil {
		if _, err := tagging.Apply.Call(acting, tagging.TagRecord{RecordType: people.Record, RecordID: *row.ContactID, TagID: *tag}); err != nil {
			a.warn(codeTag, cut(err.Error(), mostError))
		}
	}
	if row.DealID, err = a.createDeal(*row.ContactID); err != nil {
		a.warn(codeDeal, cut(err.Error(), mostError))
	}
	return a.finish()
}

func (a *accepting) finish() error {
	if len(a.warnings) > 0 {
		messages := make([]string, len(a.warnings))
		for index, known := range a.warnings {
			messages[index] = known.message
		}
		a.row.ErrorCode, a.row.ErrorMessage = &a.warnings[0].code, new(cut(strings.Join(messages, "; "), mostError))
	}
	db, err := tenant.DB(a.ctx)
	if err != nil {
		return err
	}
	a.row.Status, a.row.CreatedAt = accepted, clock.Moment{Time: clock.Now()}
	return db.Transaction(a.ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := submissionRows.Insert(a.ctx, tx, a.row); err != nil {
			return err
		}
		return change.Record(a.ctx, tx, change.Mutation{
			Record: &change.Ref{Type: people.Record, ID: *a.row.ContactID}, Type: eventSubmitted,
			Payload: map[string]any{
				"form_id": a.ID, "form_name": a.Name, "submission_id": a.row.ID, "contact_id": a.row.ContactID,
				"contact_created": a.row.ContactCreated, "deal_id": a.row.DealID,
			},
			Changes: []change.Field{
				{Field: "lead_form", New: map[string]any{"id": a.ID, "name": a.Name}}, {Field: "submission_id", New: a.row.ID},
			},
		})
	})
}
