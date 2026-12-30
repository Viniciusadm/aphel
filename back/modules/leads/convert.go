package leads

import (
	"context"
	"maps"

	"aphel/access"
	"aphel/choices"
	"aphel/contracts/crm"
	contract "aphel/contracts/leads"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/database"
	"aphel/module"
	"aphel/native"
	"aphel/record"
	"aphel/records"
)

const dealsCreate = access.Permission("deals.create")

type Disqualifying struct {
	Lead   *contract.Lead
	Reason *choices.Choice
	Note   *string
}

type Converted struct {
	Lead      *contract.Lead
	DealID    string
	CompanyID *string
}

var (
	disqualifying = &module.Hook[Disqualifying]{Key: "leads.disqualifying", Kind: module.Veto, Description: "Before a lead is disqualified with a reason; an error blocks it"}
	converted     = &module.Hook[Converted]{Key: "leads.converted", Kind: module.Action, Description: "After a lead was converted, inside the conversion transaction"}
)

func contactHook(key string, kind module.HookKind, description string) module.PluginHook {
	return module.PluginHook{Key: key, RecordType: people.Record, Kind: kind, Description: description}
}

var qualifyingForward = contract.Qualifying.Forward(module.Forwarding[contract.Lead]{
	Hook:     contactHook("lead.qualifying", module.Veto, "Before a lead is qualified in the lead inbox; values: { lead }. An error blocks the qualification"),
	RecordID: func(lead *contract.Lead) string { return lead.ID },
	Values:   func(lead *contract.Lead) any { return map[string]any{"lead": lead.Values} },
})

var disqualifyingForward = disqualifying.Forward(module.Forwarding[Disqualifying]{
	Hook:     contactHook("lead.disqualifying", module.Veto, "Before a lead is disqualified; values: { lead, reason: { id, key, name }, note }. An error blocks it"),
	RecordID: func(d *Disqualifying) string { return d.Lead.ID },
	Values: func(d *Disqualifying) any {
		return map[string]any{"lead": d.Lead.Values, "reason": map[string]any{"id": d.Reason.ID, "key": d.Reason.Key, "name": d.Reason.Name}, "note": d.Note}
	},
})

var convertingForward = contract.Converting.Forward(module.Forwarding[contract.Conversion]{
	Hook:     contactHook("lead.converting", module.Filter, "Values of the deal (and optional company) a lead conversion creates; values: { contact_id, lead, deal, company }. Return { deal?: {..}, company?: {..} } to merge field values into them (a company object makes the conversion create a company when the contact has none)"),
	RecordID: func(conversion *contract.Conversion) string { return conversion.Lead.ID },
	Values: func(conversion *contract.Conversion) any {
		return map[string]any{"contact_id": conversion.Lead.ID, "lead": conversion.Lead.Values, "deal": conversion.Deal, "company": conversion.Company}
	},
	Apply: enrich,
})

var convertedForward = converted.Forward(module.Forwarding[Converted]{
	Hook:     contactHook("lead.converted", module.Action, "After a lead was converted, inside the transaction; values: { lead, deal_id, company_id }"),
	RecordID: func(done *Converted) string { return done.Lead.ID },
	Values: func(done *Converted) any {
		return map[string]any{"lead": done.Lead.Values, "deal_id": done.DealID, "company_id": done.CompanyID}
	},
})

func enrich(conversion *contract.Conversion, patches []map[string]any) error {
	for _, patch := range patches {
		if deal, written := patch["deal"].(map[string]any); written {
			maps.Copy(conversion.Deal, deal)
		}
		if company, written := patch["company"].(map[string]any); written {
			if conversion.Company == nil {
				conversion.Company = map[string]any{}
			}
			maps.Copy(conversion.Company, company)
		}
	}
	return nil
}

func dealValues(lead *contract.Lead, request *contract.ConvertRequest) map[string]any {
	title := trimmed(request.Title)
	if title == nil {
		title = new(nameOf(lead))
	}
	values := map[string]any{"title": *title, "pipeline_id": request.PipelineID, "contact_id": lead.ID}
	for key, written := range map[string]*string{"stage_id": request.StageID, "amount": request.Amount, "currency": request.Currency} {
		if written != nil {
			values[key] = *written
		}
	}
	if company := lead.CompanyID(); company != "" {
		values["company_id"] = company
	}
	if source := lead.Values["source"]; source != nil {
		values["source"] = source
	}
	return values
}

type converter struct{}

func (converter) Convert(ctx context.Context, tx *database.Tx, lead *contract.Lead, request contract.ConvertRequest) (*contract.Converted, error) {
	conversion := &contract.Conversion{Lead: lead, Deal: dealValues(lead, &request)}
	if err := contract.Converting.Run(ctx, tx, conversion); err != nil {
		return nil, err
	}
	made := &contract.Converted{}
	if conversion.Company != nil && lead.CompanyID() == "" {
		company, err := created(ctx, tx, organizations.Record, conversion.Company)
		if err != nil {
			return nil, err
		}
		made.CompanyID, conversion.Deal["company_id"] = &company, company
	}
	deal, err := created(ctx, tx, crm.Deal, conversion.Deal)
	made.DealID = deal
	return made, err
}

func created(ctx context.Context, tx *database.Tx, kind string, values record.Values) (string, error) {
	entity, err := native.EntityOf(ctx, kind)
	if err != nil {
		return "", err
	}
	input, err := records.InputFrom(values)
	if err != nil {
		return "", err
	}
	write, err := records.CreateIn(ctx, tx, entity, input)
	if err != nil {
		return "", err
	}
	return write.Record.ID, nil
}
