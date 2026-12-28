package approvals

import (
	"context"

	"aphel/access"
	"aphel/contracts/approvals"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
)

const (
	usualPage = 20
	largePage = 100
)

type requestsInput struct {
	RecordType string            `json:"record_type"`
	RecordID   string            `json:"record_id"`
	Status     *approvals.Status `json:"status"`
	Page       *uint32           `json:"page"`
	PerPage    *uint32           `json:"per_page"`
}

type requestsPage struct {
	Data  []shownRequest `json:"data"`
	Total int            `json:"total"`
}

type decisionInput struct {
	ID      string  `json:"id"`
	Comment *string `json:"comment"`
}

func operation[I, O any](key, description string, effect module.Effect, work func(context.Context, I) (O, error)) any {
	return module.Handle(module.Operation[I, O]{Key: key}, module.Spec{Description: description, Effect: effect, Durable: effect == module.Writes}, work)
}

func onRequest(work func(ctx context.Context, id string, sent *deciding) (*shownRequest, error)) func(context.Context, decisionInput) (*shownRequest, error) {
	return func(ctx context.Context, input decisionInput) (*shownRequest, error) {
		scope, err := access.From(ctx)
		if err != nil {
			return nil, err
		}
		if scope.Plugin() != "" {
			return nil, fault.New(fault.Validation, "", "this operation needs a user actor: call it from a hook or an authenticated route")
		}
		return work(ctx, input.ID, &deciding{Comment: input.Comment})
	}
}

func deciderOf(chosen decision) func(context.Context, string, *deciding) (*shownRequest, error) {
	return func(ctx context.Context, id string, sent *deciding) (*shownRequest, error) {
		return decide(ctx, id, chosen, sent)
	}
}

var operations = []any{
	operation("approvals.requests", "Approval requests of a record the actor can read: { record_type, record_id, status?, page?, per_page? } -> { data, total }", module.Reads,
		func(ctx context.Context, input requestsInput) (*requestsPage, error) {
			page := httpapi.Page{Number: 1, Size: usualPage}
			if input.PerPage != nil {
				page.Size = min(max(int(*input.PerPage), 1), largePage)
			}
			if input.Page != nil {
				page.Number = max(int(*input.Page), 1)
			}
			found, total, err := listRequests(ctx, &requestsQuery{RecordType: &input.RecordType, RecordID: &input.RecordID, Status: input.Status}, page)
			return &requestsPage{Data: append([]shownRequest{}, found...), Total: total}, err
		}),
	operation("approvals.submit", "Ask for the approvals a record needs at a moment (needs edit access): { record_type, record_id, moment: on_demand, stage_change, quote_send or a contributed moment, target_id?, comment?, policy_key? } -> { outcome, requests }", module.Writes,
		func(ctx context.Context, input submission) (*submitted, error) { return submitRequest(ctx, &input) }),
	operation("approvals.approve", "Approve a request as an approver of its current step (needs a user actor): { id, comment? }", module.Writes, onRequest(deciderOf(approved))),
	operation("approvals.reject", "Reject a request as an approver of its current step (needs a user actor): { id, comment }", module.Writes, onRequest(deciderOf(rejected))),
	operation("approvals.cancel", "Cancel a pending request (needs a user actor): { id, comment? }", module.Writes, onRequest(cancelRequest)),
	operation("approvals.revoke", "Revoke an approval that was not used yet (needs approvals.manage and a user actor): { id, comment? }", module.Writes, onRequest(revokeRequest)),
}
