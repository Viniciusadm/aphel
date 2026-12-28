package leads

import (
	"context"
	"fmt"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/choices"
	"aphel/clock"
	contract "aphel/contracts/leads"
	"aphel/contracts/people"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/native"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	leadQualified    = "lead.qualified"
	leadDisqualified = "lead.disqualified"
	leadConverted    = "lead.converted"

	longestNote = 2000
)

type disqualifyRequest struct {
	_        payload.Strict
	ReasonID string  `json:"reason_id"`
	Note     *string `json:"note"`
}

type convertRequest struct {
	_          payload.Strict
	PipelineID string  `json:"pipeline_id"`
	StageID    *string `json:"stage_id"`
	Title      *string `json:"title"`
	Amount     *string `json:"amount"`
	Currency   *string `json:"currency"`
}

type outcome struct {
	ContactID string  `json:"contact_id"`
	Stage     *string `json:"lifecycle_stage"`
	DealID    *string `json:"deal_id"`
}

func notLead() error {
	return fault.New(fault.Conflict, "contact_not_lead", "the contact is not in a lifecycle stage that allows this action")
}

func nameOf(lead *contract.Lead) string {
	name, _ := lead.Values["name"].(string)
	if trimmed(&name) == nil {
		return lead.ID
	}
	return name
}

func stageOf(lead *contract.Lead) *string {
	stage, written := lead.Values[stageField].(string)
	if !written {
		return nil
	}
	return &stage
}

type acting struct {
	entity *record.Entity
	lead   *contract.Lead
}

func leadOf(ctx context.Context, written string, allowed ...string) (*acting, error) {
	if err := access.Require(ctx, people.Update); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, notLead()
	}
	entity, err := native.EntityOf(ctx, people.Record)
	if err != nil {
		return nil, err
	}
	if reachable, err := query.Allows(ctx, entity, people.Update, id); err != nil {
		return nil, err
	} else if !reachable {
		return nil, notLead()
	}
	values, err := records.Load(ctx, entity, id)
	if err != nil {
		return nil, err
	}
	if values == nil {
		return nil, notLead()
	}
	lead, err := contract.FromRecord(values)
	if err != nil {
		return nil, err
	}
	for _, stage := range allowed {
		if same(stageOf(lead), &stage) {
			return &acting{entity, lead}, nil
		}
	}
	return nil, notLead()
}

type step struct {
	to      *string
	event   string
	payload map[string]any
	audited []change.Field
}

func (a *acting) advance(ctx context.Context, tx *database.Tx, next *step) error {
	input := &records.Input{Values: record.Values{stageField: nil}, Custom: record.Values{}, Expected: &a.lead.UpdatedAt}
	if next.to != nil {
		input.Values[stageField] = *next.to
	}
	write, err := records.ChangeIn(ctx, tx, a.entity, a.lead.ID, input)
	if err != nil {
		return err
	}
	next.payload["name"], next.payload["from_stage"], next.payload["to_stage"] = nameOf(a.lead), a.lead.Values[stageField], next.to
	return change.Record(ctx, tx, change.Mutation{
		Record: &write.Record, Type: next.event, Payload: next.payload, Changes: append(append([]change.Field{}, write.Changes...), next.audited...),
	})
}

func qualify(ctx context.Context, id string) (*outcome, error) {
	a, err := leadOf(ctx, id, leadStage)
	if err != nil {
		return nil, err
	}
	to := new(qualifiedStage)
	return &outcome{ContactID: a.lead.ID, Stage: to}, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := contract.Qualifying.Run(ctx, tx, a.lead); err != nil {
			return err
		}
		return a.advance(ctx, tx, &step{to: to, event: leadQualified, payload: map[string]any{}})
	})
}

func (r *disqualifyRequest) check(ctx context.Context) (reason *choices.Choice, note *string, err error) {
	var problems fault.Problems
	if id, valid := clock.ParseID(r.ReasonID); valid {
		if reason, err = reasons.ByID(ctx, id); err != nil {
			return nil, nil, err
		}
	}
	if reason == nil {
		problems.Check("reason_id", "must be a disqualification reason of the organization")
	} else if !reason.Active {
		problems.Check("reason_id", "the reason is inactive")
	}
	if note = trimmed(r.Note); note != nil && utf8.RuneCountInString(*note) > longestNote {
		problems.Check("note", fmt.Sprintf("must have at most %d characters", longestNote))
	}
	return reason, note, problems.Failure("invalid disqualification")
}

func disqualify(ctx context.Context, id string, request *disqualifyRequest) (*outcome, error) {
	a, err := leadOf(ctx, id, leadStage, qualifiedStage)
	if err != nil {
		return nil, err
	}
	reason, note, err := request.check(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := readSettings(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	next := &step{
		to: settings.Disqualified, event: leadDisqualified,
		payload: map[string]any{"reason": map[string]any{"id": reason.ID, "key": reason.Key, "name": reason.Name}, "has_note": note != nil},
		audited: []change.Field{{Field: "disqualification_reason", New: reason.Name}},
	}
	if note != nil {
		next.audited = append(next.audited, change.Field{Field: "disqualification_note", New: *note})
	}
	made := &disqualification{a.lead.ID, reason, note, stageOf(a.lead), clock.Now()}
	return &outcome{ContactID: a.lead.ID, Stage: next.to}, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := disqualifying.Run(ctx, tx, &Disqualifying{a.lead, reason, note}); err != nil {
			return err
		}
		if err := a.advance(ctx, tx, next); err != nil {
			return err
		}
		return made.insert(ctx, tx, change.ActorOf(scope))
	})
}

func convert(ctx context.Context, id string, request *convertRequest) (*outcome, error) {
	if err := access.Require(ctx, dealsCreate); err != nil {
		return nil, err
	}
	a, err := leadOf(ctx, id, leadStage, qualifiedStage)
	if err != nil {
		return nil, err
	}
	converter, err := module.Require[contract.Converter](ctx, "service_unavailable", "lead conversion is not enabled")
	if err != nil {
		return nil, err
	}
	settings, err := readSettings(ctx)
	if err != nil {
		return nil, err
	}
	next := &step{to: &settings.rule(dealCreated).Target, event: leadConverted}
	result := &outcome{ContactID: a.lead.ID, Stage: next.to}
	return result, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		version, err := records.LockVersion(ctx, tx, a.entity, a.lead.ID)
		if err != nil {
			return err
		}
		if version == nil {
			return notLead()
		}
		if err := crud.CheckVersion(&a.lead.UpdatedAt, *version); err != nil {
			return err
		}
		made, err := converter.Convert(ctx, tx, a.lead, contract.ConvertRequest{
			PipelineID: request.PipelineID, StageID: request.StageID, Title: request.Title, Amount: request.Amount, Currency: request.Currency,
		})
		if err != nil {
			return err
		}
		result.DealID, next.payload = &made.DealID, map[string]any{"deal_id": made.DealID}
		if err := a.advance(ctx, tx, next); err != nil {
			return err
		}
		return converted.Run(ctx, tx, &Converted{a.lead, made.DealID, made.CompanyID})
	})
}
