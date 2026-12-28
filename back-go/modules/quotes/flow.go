package quotes

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/contracts/crm"
	"aphel/contracts/email"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/jobs"
	"aphel/mailtext"
	"aphel/module"
	"aphel/records"
	"aphel/text"
)

const (
	longestComment  = 2_000
	longestName     = 160
	linkPlaceholder = "{{quote_link}}"
	syncJob         = "quote.deal_sync"

	acceptedEvent     = "quote.accepted"
	dealAcceptedEvent = "deal.quote_accepted"
	onlyDraft         = "only a draft quote can be sent for approval"
	invalidAcceptance = "invalid acceptance"
)

var nameProblem = fmt.Sprintf("must have between 1 and %d characters", longestName)

type submitRequest struct {
	Comment *string `json:"comment"`
}

type sendRequest struct {
	To        []email.Address `json:"to,default"`
	Cc        []email.Address `json:"cc,default"`
	Subject   *string         `json:"subject"`
	HTML      *string         `json:"body_html"`
	MailboxID *string         `json:"mailbox_id"`
}

type acceptRequest struct {
	Name  *string `json:"name"`
	Email *string `json:"email"`
	Note  *string `json:"note"`
}

type accepting struct {
	*quote
	name, address string
	manual        bool
}

var acceptingHook = &module.Hook[accepting]{
	Key: "QuoteAccepting", Args: "AcceptingQuote", Kind: module.Veto,
	Description: "Before a quote is accepted (on its public page or manually by a user); an error blocks the acceptance",
}

func forwardedAcceptance() []any {
	return acceptingHook.Forward(module.Forwarding[accepting]{
		Hook: module.PluginHook{
			Key: "quote.accepting", RecordType: kind, Kind: module.Veto,
			Description: "Before a quote is accepted (public page or manually); values: { quote, deal_id, acceptor: { name, email }, manual }. An error blocks the acceptance",
		},
		RecordID: func(a *accepting) string { return a.ID },
		Values: func(a *accepting) any {
			return map[string]any{
				"quote": with(a.snapshot(), map[string]any{"id": a.ID}), dealField: a.DealID,
				"acceptor": map[string]any{"name": a.name, "email": a.address}, "manual": a.manual,
			}
		},
	})
}

func (q *quote) usable(ctx context.Context, verb, closed string) error {
	switch {
	case !q.Current:
		return notCurrent("only the current version of a quote can be used")
	case q.Status == pending:
		return awaiting("the quote is waiting for approval and cannot be " + verb + " yet")
	case !q.Status.sendable():
		return refusedMove(closed)
	}
	return nil
}

func (q *quote) filled(ctx context.Context) ([]item, error) {
	rows, err := readItems(ctx, q.ID)
	if err == nil && len(rows) == 0 {
		err = fault.New(fault.Validation, "quote_has_no_items", "add at least one item to the quote")
	}
	return rows, err
}

func (q *quote) inTime(ctx context.Context, action string) error {
	day, err := today(ctx)
	if err == nil && q.lapsed(day) {
		err = fault.New(fault.Conflict, codeExpired, "the quote validity date has passed; change it before "+action)
	}
	return err
}

type flag struct {
	exceeds, known bool
}

func (q *quote) flagged(ctx context.Context, rows []item) (flag, error) {
	copied := *q
	counted, err := copied.add(rows)
	if err != nil {
		return flag{}, nil
	}
	limit, err := q.limit(ctx)
	return flag{counted.exceed(rows, limit), true}, err
}

func (q *quote) mark(ctx context.Context, tx *database.Tx, found flag) error {
	if !found.known || found.exceeds == q.Exceeds {
		return nil
	}
	q.Exceeds = found.exceeds
	changes := []change.Field{{Field: "exceeds_discount_limit", Old: !found.exceeds, New: found.exceeds}}
	if err := quotes.Update(ctx, tx, q); err != nil {
		return err
	}
	return q.report(ctx, tx, "quote.updated", records.ChangesPayload(changes).(map[string]any), changes)
}

func asSystem(ctx context.Context, known *string) context.Context {
	circumstances := change.From(ctx)
	circumstances.IP = known
	return change.By(change.With(ctx, circumstances), change.Actor{Kind: "system"})
}

func (q *quote) report(ctx context.Context, tx *database.Tx, event string, extra map[string]any, changes []change.Field) error {
	return q.record(asSystem(ctx, nil), tx, event, extra, changes)
}

func (q *quote) record(ctx context.Context, tx *database.Tx, event string, extra map[string]any, changes []change.Field) error {
	subject := q.ref()
	return change.Record(ctx, tx, change.Mutation{Record: &subject, Type: event, Payload: q.payload(extra), Changes: changes})
}

func (q *quote) tellDeal(ctx context.Context, tx *database.Tx, event string, extra map[string]any) error {
	return change.Publish(ctx, tx, change.Mutation{Record: &change.Ref{Type: crm.Deal, ID: q.DealID}, Type: event, Payload: q.dealPayload(extra)})
}

func (q *quote) store(ctx context.Context, tx *database.Tx, state status, now clock.Moment) error {
	q.Status, q.UpdatedAt = state, now
	return quotes.Update(ctx, tx, q)
}

func outcomeOf(outcome *approvals.Outcome) map[string]any {
	name, ids := "not_required", []string{}
	if outcome.Required {
		name = "pending"
		if outcome.Approved {
			name = "approved"
		}
	}
	for _, request := range outcome.Requests {
		ids = append(ids, request.ID)
	}
	return map[string]any{"approval": name, "approval_request_ids": ids}
}

func submit(ctx context.Context, id string, request *submitRequest) (string, error) {
	known, err := find(ctx, crm.UpdateQuotes, id)
	if err != nil {
		return "", err
	}
	if !known.Current {
		return "", notCurrent("only the current version of a quote can be used")
	}
	if known.Status != drafting {
		return "", refusedMove(onlyDraft)
	}
	rows, err := known.filled(ctx)
	if err != nil {
		return "", err
	}
	found, err := known.flagged(ctx, rows)
	if err != nil {
		return "", err
	}
	var comment *string
	if written := text.Cut(chosen(request.Comment), longestComment); written != "" {
		comment = &written
	}
	return known.ID, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		locked, err := lock(ctx, tx, known.ID)
		if err != nil {
			return err
		}
		if locked.Status != drafting || !locked.Current {
			return refusedMove(onlyDraft)
		}
		if err := locked.mark(ctx, tx, found); err != nil {
			return err
		}
		outcome := &approvals.Outcome{}
		gate, present, err := module.Provider[approvals.Gate](ctx)
		if err == nil && present {
			outcome, err = gate.Submit(ctx, tx, approvals.Submission{Checkpoint: sendable(known.ID), Comment: comment})
		}
		if err != nil {
			return err
		}
		next := approved
		if outcome.Required && !outcome.Approved {
			next = pending
		}
		if err := locked.store(ctx, tx, next, clock.Moment{Time: clock.Now()}); err != nil {
			return err
		}
		if err := locked.record(ctx, tx, "quote.submitted", outcomeOf(outcome), became(drafting, next)); err != nil || next == pending {
			return err
		}
		return locked.record(ctx, tx, "quote.approved", outcomeOf(outcome), nil)
	})
}

func bodyWith(written *string, link string) string {
	address := mailtext.Escape(link)
	anchor := `<a href="` + address + `">` + address + `</a>`
	switch {
	case chosen(written) == "":
		return "<p>Segue a cotação para sua análise:</p><p>" + anchor + "</p>"
	case strings.Contains(*written, linkPlaceholder):
		return strings.ReplaceAll(*written, linkPlaceholder, anchor)
	}
	return *written + "<p>" + anchor + "</p>"
}

func (q *quote) letter(ctx context.Context, request *sendRequest) (*email.Send, error) {
	to := request.To
	if len(to) == 0 {
		address, err := contactAddress(ctx, q.ContactID)
		if err != nil {
			return nil, err
		}
		if address == nil {
			return nil, fault.Field("invalid quote e-mail", "to", "add at least one recipient")
		}
		to = []email.Address{*address}
	}
	subject := chosen(request.Subject)
	if subject == "" {
		subject = fmt.Sprintf("Cotação nº %d — %s", q.Number, q.Title)
	}
	return &email.Send{MailboxID: request.MailboxID, To: to, Cc: request.Cc, Subject: &subject, Record: &email.RecordInput{Type: crm.Deal, ID: q.DealID}}, nil
}

func send(ctx context.Context, id string, request *sendRequest) (string, error) {
	known, err := find(ctx, crm.SendQuotes, id)
	if err != nil {
		return "", err
	}
	const closed = "this quote can no longer be sent"
	if err := known.usable(ctx, "sent", closed); err != nil {
		return "", err
	}
	rows, err := known.filled(ctx)
	if err != nil {
		return "", err
	}
	if err := known.inTime(ctx, "sending"); err != nil {
		return "", err
	}
	letter, err := known.letter(ctx, request)
	if err != nil {
		return "", err
	}
	found, err := known.flagged(ctx, rows)
	if err != nil {
		return "", err
	}
	signs, err := ensureSigner(ctx)
	if err != nil {
		return "", err
	}
	sender, err := email.FindSender(ctx)
	if err != nil {
		return "", err
	}
	return known.ID, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		locked, err := lock(ctx, tx, known.ID)
		if err != nil {
			return err
		}
		if !locked.Current || !locked.Status.sendable() {
			return refusedMove(closed)
		}
		if locked.PublicKey == nil {
			locked.PublicKey = new(newPublicKey())
		}
		link, err := signs.link(ctx, *locked.PublicKey)
		if err != nil {
			return err
		}
		letter.HTML = new(bodyWith(request.HTML, link))
		if err := locked.mark(ctx, tx, found); err != nil {
			return err
		}
		return locked.deliver(ctx, tx, sender, letter)
	})
}

func (q *quote) deliver(ctx context.Context, tx *database.Tx, sender email.Sender, letter *email.Send) error {
	previous, now := q.Status, clock.Moment{Time: clock.Now()}
	if previous != sent {
		if err := checkApproval(ctx, tx, q.ID); err != nil {
			return err
		}
	}
	q.SentAt, q.SentBy = &now, records.Creator(ctx)
	if err := q.store(ctx, tx, sent, now); err != nil {
		return err
	}
	recipients := make([]string, len(letter.To))
	for index := range letter.To {
		recipients[index] = letter.To[index].Address
	}
	extra := map[string]any{"recipients": recipients, "resent": previous == sent}
	if err := q.record(ctx, tx, "quote.sent", extra, became(previous, sent)); err != nil {
		return err
	}
	if err := q.tellDeal(ctx, tx, "deal.quote_sent", extra); err != nil {
		return err
	}
	_, err := sender.Enqueue(ctx, tx, letter)
	return err
}

func (q *quote) acceptor(ctx context.Context, request *acceptRequest) (name, address string, err error) {
	var problems fault.Problems
	if name = chosen(request.Name); name == "" {
		title, err := titleOf(ctx, crm.Contact, q.ContactID)
		if err != nil {
			return "", "", err
		}
		if title != nil {
			name = *title
		}
	}
	if name == "" || utf8.RuneCountInString(name) > longestName {
		problems.Check("name", nameProblem)
	}
	if written := chosen(request.Email); written != "" {
		var refused error
		if address, refused = field.NormalizeEmail(written); refused != nil {
			problems.Check("email", refused.Error())
		}
	} else {
		known, err := contactAddress(ctx, q.ContactID)
		if err != nil {
			return "", "", err
		}
		if known != nil {
			address = known.Address
		}
	}
	if utf8.RuneCountInString(chosen(request.Note)) > longestComment {
		problems.Check("note", fmt.Sprintf("must have at most %d characters", longestComment))
	}
	return name, address, problems.Failure(invalidAcceptance)
}

func accept(ctx context.Context, id string, request *acceptRequest) (string, error) {
	known, err := find(ctx, crm.UpdateQuotes, id)
	if err != nil {
		return "", err
	}
	const closed = "this quote can no longer be accepted"
	if err := known.usable(ctx, "accepted", closed); err != nil {
		return "", err
	}
	if _, err := known.filled(ctx); err != nil {
		return "", err
	}
	if err := known.inTime(ctx, "accepting"); err != nil {
		return "", err
	}
	name, address, err := known.acceptor(ctx, request)
	if err != nil {
		return "", err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return "", err
	}
	return known.ID, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		locked, err := lock(ctx, tx, known.ID)
		if err != nil {
			return err
		}
		if !locked.Current || !locked.Status.sendable() {
			return refusedMove(closed)
		}
		if locked.Status != sent {
			if err := checkApproval(ctx, tx, known.ID); err != nil {
				return err
			}
		}
		var note any
		if written := chosen(request.Note); written != "" {
			note = written
		}
		extra := map[string]any{"accepted_by_name": name, "accepted_by_email": nil, "manual": true, "recorded_by": scope.UserID, "note": note, "requested_by": locked.OwnerID}
		if address != "" {
			extra["accepted_by_email"] = address
		}
		locked.AcceptedIP, locked.AcceptedBy = change.From(ctx).IP, &scope.UserID
		return locked.accept(ctx, tx, name, address, extra)
	})
}

func (q *quote) accept(ctx context.Context, tx *database.Tx, name, address string, extra map[string]any) error {
	previous, now := q.Status, clock.Moment{Time: clock.Now()}
	q.Status, q.UpdatedAt, q.AcceptedAt, q.AcceptedName, q.AcceptedEmail = accepted, now, &now, &name, &address
	if err := acceptingHook.Run(ctx, tx, &accepting{q, name, address, q.AcceptedBy != nil}); err != nil {
		return err
	}
	if err := q.store(ctx, tx, accepted, now); err != nil {
		return err
	}
	if err := q.record(ctx, tx, acceptedEvent, extra, became(previous, accepted)); err != nil {
		return err
	}
	if err := q.tellDeal(ctx, tx, dealAcceptedEvent, extra); err != nil {
		return err
	}
	_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: syncJob, Payload: map[string]any{"quote_id": q.ID}, UniqueKey: "quote-deal-sync:" + q.ID})
	return err
}

type linkView struct {
	URL string `json:"url"`
}

func linkOf(ctx context.Context, id string) (*linkView, error) {
	known, err := find(ctx, crm.ReadQuotes, id)
	if err != nil {
		return nil, err
	}
	url, err := known.url(ctx)
	if err == nil && url == nil {
		err = fault.New(fault.Conflict, "quote_not_sent", "the quote has not been sent yet")
	}
	if err != nil {
		return nil, err
	}
	return &linkView{*url}, nil
}
