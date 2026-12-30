package quotes

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/contracts/crm"
	lines "aphel/contracts/line_items"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/native"
	"aphel/outbox"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	expireJob        = "quotes.expire"
	longestSyncError = 500
)

type syncFailure struct {
	reason  string
	code    *string
	message string
}

func failed(reason string, err error) *syncFailure {
	known := fault.From(err)
	failure := &syncFailure{reason: reason, message: known.Public()}
	switch {
	case known.Code != "":
		failure.code = &known.Code
	case known.Kind == fault.Validation:
		failure.code = new("validation_error")
	}
	return failure
}

func (f *syncFailure) text() *string {
	if f == nil {
		return nil
	}
	written := f.reason + ": " + f.message
	if f.code != nil {
		written += " (" + *f.code + ")"
	}
	written = text.Cut(written, longestSyncError)
	return &written
}

func expected(err error) bool {
	switch fault.From(err).Kind {
	case fault.Conflict, fault.Forbidden, fault.NotFound, fault.Validation:
		return true
	}
	return false
}

func syncDeal(ctx context.Context, reserved jobs.Reserved) error {
	var order struct {
		QuoteID string `json:"quote_id"`
	}
	_ = json.Unmarshal(reserved.Payload, &order)
	id, valid := clock.ParseID(order.QuoteID)
	if !valid {
		return nil
	}
	known, err := anyQuote(ctx, "id", id)
	if fault.Is(err, "quote_not_found") {
		return nil
	}
	if err != nil {
		return err
	}
	if known.Status != accepted || known.SyncedAt != nil {
		return nil
	}
	var acting *access.Scope
	if owner := known.responsible(); owner != nil {
		app, err := module.From(ctx)
		if err != nil {
			return err
		}
		if acting, err = app.LoadScope(ctx, *owner); err != nil {
			return err
		}
	}
	if acting == nil {
		return known.finish(ctx, false, &syncFailure{reason: "owner_not_member", message: "the quote owner is no longer an active user"})
	}
	failure, err := known.apply(access.With(ctx, acting))
	switch {
	case err == nil:
		return known.finish(ctx, true, failure)
	case expected(err):
		return known.finish(ctx, false, failed("items_failed", err))
	}
	return err
}

func (q *quote) apply(ctx context.Context) (*syncFailure, error) {
	deal, err := findDeal(ctx, q.DealID)
	if err != nil {
		return nil, err
	}
	if deal.currency != q.Currency {
		return nil, fault.Newf(fault.Validation, "currency_mismatch", "the deal uses %s but the quote uses %s", deal.currency, q.Currency)
	}
	rows, err := readItems(ctx, q.ID)
	if err != nil {
		return nil, err
	}
	managed, err := replaceLines(ctx, deal.id, rows)
	if err != nil {
		return nil, err
	}
	if !managed {
		if err := changeDeal(ctx, deal.id, record.Values{"amount": lines.Money(q.Total)}); err != nil {
			return nil, err
		}
	}
	chosen, err := readSettings(ctx)
	if err != nil {
		return nil, err
	}
	stage := chosen.Stages[deal.pipelineID]
	if stage == "" || !deal.open || deal.stageID == stage {
		return nil, nil
	}
	if err := changeDeal(ctx, deal.id, record.Values{stageField: stage}); err != nil {
		if expected(err) {
			return failed("stage_move_failed", err), nil
		}
		return nil, err
	}
	return nil, nil
}

func replaceLines(ctx context.Context, id string, rows []item) (bool, error) {
	provider, found, err := module.Provider[lines.Lines](ctx)
	if err != nil || !found {
		return false, err
	}
	written := make([]lines.Line, len(rows))
	for index := range rows {
		written[index] = rows[index].line()
	}
	return provider.Replace(ctx, change.Ref{Type: crm.Deal, ID: id}, written)
}

func changeDeal(ctx context.Context, id string, values record.Values) error {
	owner, err := native.EntityOf(ctx, crm.Deal)
	if err == nil {
		_, err = records.Rewrite(ctx, owner, id, values)
	}
	return err
}

func (q *quote) finish(ctx context.Context, synced bool, failure *syncFailure) error {
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		locked, err := lock(ctx, tx, q.ID)
		if fault.Is(err, "quote_not_found") {
			return nil
		}
		if err != nil || locked.SyncedAt != nil {
			return err
		}
		if synced {
			locked.SyncedAt = &clock.Moment{Time: clock.Now()}
		}
		locked.SyncError = failure.text()
		if err := quotes.Update(ctx, tx, locked); err != nil {
			return err
		}
		extra := map[string]any{"requested_by": locked.OwnerID}
		if failure == nil {
			return locked.report(ctx, tx, "quote.deal_synced", extra, nil)
		}
		return locked.report(ctx, tx, "quote.deal_sync_failed", with(extra, map[string]any{
			"reason": failure.reason, "code": failure.code, "message": failure.message, "items_synced": synced,
		}), nil)
	})
}

func expireAll(ctx context.Context, _ jobs.Reserved) error {
	day, err := today(ctx)
	if err != nil {
		return err
	}
	ids, err := overdue(ctx, day)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := expire(ctx, id, day); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		slog.InfoContext(ctx, "quotes expired", "expired", len(ids))
	}
	return nil
}

func expire(ctx context.Context, id string, day clock.Day) error {
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		locked, err := lock(ctx, tx, id)
		if fault.Is(err, "quote_not_found") {
			return nil
		}
		if err != nil || locked.Status != sent || !locked.lapsed(day) {
			return err
		}
		now := clock.Moment{Time: clock.Now()}
		locked.ExpiredAt = &now
		if err := locked.store(ctx, tx, expired, now); err != nil {
			return err
		}
		return locked.report(ctx, tx, "quote.expired", map[string]any{validField: locked.ValidUntil}, became(sent, expired))
	})
}

var approvalConsumer = outbox.Consumer{
	Name: "quotes.approvals",
	Accepts: func(event string) bool {
		return event == approvals.EventApproved || event == approvals.EventRejected || event == approvals.EventCancelled
	},
	Consume: applyApproval,
}

type decision struct {
	Moment      *string `json:"moment"`
	RequestID   any     `json:"request_id"`
	RequestedBy any     `json:"requested_by"`
	Comment     any     `json:"resolution_comment"`
}

func applyApproval(ctx context.Context, event change.Event) error {
	if event.Record == nil || event.Record.Type != kind {
		return nil
	}
	var made decision
	if err := json.Unmarshal(event.Payload, &made); err != nil {
		return fmt.Errorf("approval event: %w", err)
	}
	if made.Moment != nil && *made.Moment != string(approvals.QuoteSend) {
		return nil
	}
	known, err := anyQuote(ctx, "id", event.Record.ID)
	if fault.Is(err, "quote_not_found") {
		return nil
	}
	if err != nil || known.Status != pending || !known.Current {
		return err
	}
	next, err := known.decided(ctx, event.Type)
	if err != nil || next == "" {
		return err
	}
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		locked, err := lock(ctx, tx, known.ID)
		if err != nil || locked.Status != pending {
			return err
		}
		if event.Type == approvals.EventRejected {
			if err := cancelApprovals(ctx, tx, *event.Record, "another approval was rejected"); err != nil {
				return err
			}
		}
		if err := locked.store(ctx, tx, next, clock.Moment{Time: clock.Now()}); err != nil {
			return err
		}
		name := "quote.approved"
		if next == drafting {
			name = "quote.returned_to_draft"
		}
		return locked.report(ctx, tx, name, map[string]any{
			"approval_event": event.Type, "approval_request_id": made.RequestID, "requested_by": made.RequestedBy, "comment": made.Comment,
		}, became(pending, next))
	})
}

func (q *quote) decided(ctx context.Context, event string) (status, error) {
	gate, found, err := module.Provider[approvals.Gate](ctx)
	if err != nil {
		return "", err
	}
	var requests []approvals.Request
	if found {
		if requests, err = gate.RequestsFor(ctx, q.ref()); err != nil {
			return "", err
		}
	}
	waiting, refused := q.undecided(requests)
	switch {
	case event == approvals.EventApproved && !waiting && !refused:
		return approved, nil
	case event == approvals.EventRejected, event == approvals.EventCancelled && !waiting:
		return drafting, nil
	}
	return "", nil
}

func (q *quote) undecided(requests []approvals.Request) (waiting, refused bool) {
	for _, request := range requests {
		if request.Moment != approvals.QuoteSend {
			continue
		}
		waiting = waiting || request.Status == approvals.Pending
		sinceSubmitted := request.ResolvedAt != nil && request.ResolvedAt.After(q.UpdatedAt.Time)
		refused = refused || request.Status == approvals.Rejected && sinceSubmitted
	}
	return waiting, refused
}
