package quotes

import (
	"context"
	"strings"

	"aphel/change"
	"aphel/contracts/approvals"
	"aphel/contracts/crm"
	"aphel/contracts/email"
	"aphel/contracts/pricing"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/native"
	"aphel/record"
	"aphel/records"

	"github.com/shopspring/decimal"
)

const (
	codeDealMissing = "deal_not_found"
	pipelineField   = "pipeline_id"
	stageField      = "stage_id"
)

type deal struct {
	id, title, currency  string
	contactID, companyID *string
	pipelineID, stageID  string
	open                 bool
}

func written(values record.Values, key string) *string {
	if written, _ := values[key].(string); written != "" {
		return &written
	}
	return nil
}

func load(ctx context.Context, kind, id string) (record.Values, error) {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	return records.Load(ctx, owner, id)
}

func findDeal(ctx context.Context, id string) (*deal, error) {
	found, err := load(ctx, crm.Deal, id)
	if err != nil {
		return nil, err
	}
	pipeline, stage := written(found, pipelineField), written(found, stageField)
	if pipeline == nil || stage == nil {
		return nil, dealMissing()
	}
	plain := func(key string) string { value, _ := found[key].(string); return value }
	return &deal{
		id: id, title: plain(titleField), currency: plain("currency"), contactID: written(found, contactField), companyID: written(found, companyField),
		pipelineID: *pipeline, stageID: *stage, open: plain(statusField) == "open",
	}, nil
}

func findList(ctx context.Context, id string) (*pricing.Summary, error) {
	provider, found, err := module.Provider[pricing.Lists](ctx)
	if err != nil || !found {
		return nil, err
	}
	return provider.Find(ctx, id)
}

func expand(ctx context.Context, product string, list *string) (*pricing.Expansion, error) {
	provider, found, err := module.Provider[pricing.Bundles](ctx)
	if err != nil || !found {
		return nil, err
	}
	return provider.Expand(ctx, product, list)
}

func (q *quote) limit(ctx context.Context) (*decimal.Decimal, error) {
	owner := q.responsible()
	provider, found, err := module.Provider[pricing.DiscountLimits](ctx)
	if err != nil || !found || owner == nil {
		return nil, err
	}
	return provider.MaxDiscount(ctx, *owner)
}

func contactAddress(ctx context.Context, id *string) (*email.Address, error) {
	if id == nil {
		return nil, nil
	}
	found, err := load(ctx, crm.Contact, *id)
	if fault.Forbids(err) || err != nil && fault.From(err).Kind == fault.NotFound {
		return nil, nil
	}
	address := written(found, "email")
	if err != nil || address == nil {
		return nil, err
	}
	name := written(found, "name")
	if name == nil {
		var parts []string
		for _, key := range []string{"first_name", "last_name"} {
			if part := written(found, key); part != nil {
				parts = append(parts, *part)
			}
		}
		full := strings.Join(parts, " ")
		name = &full
	}
	if strings.TrimSpace(*name) == "" {
		name = nil
	}
	return &email.Address{Address: *address, Name: name}, nil
}

func titleOf(ctx context.Context, kind string, id *string) (*string, error) {
	if id == nil {
		return nil, nil
	}
	labels, err := records.Labels(ctx, kind, []string{*id})
	label, visible := labels[*id]
	if err != nil || !visible {
		return nil, err
	}
	if label.Title == nil {
		return id, nil
	}
	return label.Title, nil
}

func sendable(id string) approvals.Checkpoint {
	return approvals.Checkpoint{Record: change.Ref{Type: kind, ID: id}, Moment: approvals.QuoteSend}
}

func awaiting(message string) error {
	return fault.New(fault.Conflict, approvals.CodePending, message)
}

func refusedMove(message string) error { return fault.New(fault.Conflict, codeTransition, message) }

func cancelApprovals(ctx context.Context, tx *database.Tx, subject change.Ref, reason string) error {
	gate, found, err := module.Provider[approvals.Gate](ctx)
	if err != nil || !found {
		return err
	}
	_, err = gate.CancelOpen(ctx, tx, subject, reason)
	return err
}

func checkApproval(ctx context.Context, tx *database.Tx, id string) error {
	gate, found, err := module.Provider[approvals.Gate](ctx)
	if err != nil || !found {
		return err
	}
	return gate.Check(ctx, tx, sendable(id))
}

func dealMissing() error { return fault.New(fault.NotFound, codeDealMissing, "deal was not found") }
