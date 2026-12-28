package triage

import (
	"context"
	"net/http"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/tickets"
	"aphel/httpapi"
	"aphel/modules/tickets/desk"
	"aphel/record"
)

const (
	NotFound    = "ticket_inbound_not_found"
	codeInvalid = "ticket_inbound_invalid"
)

type conversion struct {
	Contact *string `json:"contact_id"`
	Notice  *string `json:"notice"`
}

type rejection struct {
	Category string `json:"category"`
}

type senderInput struct {
	Pattern string `json:"pattern"`
	Verdict string `json:"verdict"`
}

type receivedMessage struct {
	Body      string       `json:"body"`
	QuoteLine *int         `json:"quote_line"`
	At        clock.Moment `json:"at"`
	Files     []string     `json:"files"`
}

type wholeMessage struct {
	Messages []receivedMessage `json:"messages"`
	Complete bool              `json:"complete"`
}

func Mount(r *httpapi.Group) {
	r.Get("/tickets/triage/{id}/message", desk.Shown(showMessage))
	r.Post("/tickets/triage/{id}/convert", desk.Answered(convertByHand))
	r.Post("/tickets/triage/{id}/reject", desk.Answered(reject))
	r.Post("/tickets/triage/{id}/dismiss", desk.Shown(dismiss))
	r.Get("/tickets/triage/senders", answerSenders)
	r.Post("/tickets/triage/senders", answerSaveSender)
	r.Delete("/tickets/triage/senders/{id}", answerDropSender)
}

func refused(field, problem string) error {
	return desk.Refused(codeInvalid, "invalid received message action", field, problem)
}

func received(ctx context.Context, id string) (record.Values, error) {
	if err := access.Require(ctx, tickets.Triage); err != nil {
		return nil, err
	}
	return desk.Named(ctx, tickets.Inbound, id, NotFound, "received message not found")
}

func after(ctx context.Context, id string, err error) (record.Values, error) {
	if err != nil {
		return nil, err
	}
	return desk.Named(ctx, tickets.Inbound, id, NotFound, "received message not found")
}

func showMessage(ctx context.Context, id string) (*wholeMessage, error) {
	item, err := received(ctx, id)
	if err != nil {
		return nil, err
	}
	createdAt, valid := desk.MomentOf(item, "created_at")
	if !valid {
		createdAt = clock.Now()
	}
	whole, err := written(ctx, desk.ID(item, "conversation_id"), createdAt)
	if err != nil || whole.Complete {
		return whole, err
	}
	excerpt, _ := item["excerpt"].(string)
	if strings.TrimSpace(excerpt) == "" {
		excerpt = ""
	}
	whole.Messages = []receivedMessage{{Body: excerpt, At: clock.Moment{Time: createdAt}, Files: []string{}}}
	return whole, nil
}

func written(ctx context.Context, conversation string, since time.Time) (*wholeMessage, error) {
	whole := &wholeMessage{}
	known := conversations(ctx)
	if known == nil || conversation == "" {
		return whole, nil
	}
	found, err := known.ReceivedSince(ctx, conversation, since)
	for _, message := range found {
		whole.Messages = append(whole.Messages, receivedMessage{message.Body, message.QuoteLine, clock.Moment{Time: message.At}, listOf(message.Files)})
	}
	whole.Complete = len(found) > 0
	return whole, err
}

func convertByHand(ctx context.Context, written string, input *conversion) (record.Values, error) {
	item, err := received(ctx, written)
	if err != nil || desk.Text(item, "status") == converted {
		return item, err
	}
	id := desk.ID(item, "id")
	if input.Notice != nil {
		subject := aCustomer
		switch *input.Notice {
		case internal:
			subject = theCompany
		case notice:
		default:
			return nil, refused("notice", "must be internal or notice")
		}
		return after(ctx, id, openNotice(ctx, id, item, byHand, subject))
	}
	contact := httpapi.Trimmed(input.Contact)
	if contact == "" {
		contact = desk.Text(item, "contact_id")
	}
	changes := record.Values{"category": request, "status": Awaiting, "reason": byHand}
	if contact != "" {
		if _, valid := clock.ParseID(contact); !valid {
			return nil, refused("contact_id", "must be a contact id")
		}
		changes["contact_id"] = contact
	}
	if err := save(ctx, id, changes); err != nil || contact == "" {
		return after(ctx, id, err)
	}
	return after(ctx, id, LinkContact(ctx, id, contact, nil))
}

func reject(ctx context.Context, written string, input *rejection) (record.Values, error) {
	if err := access.Require(ctx, tickets.Triage); err != nil {
		return nil, err
	}
	category := input.Category
	if !rejectable(category) {
		return nil, refused("category", "must be spam, promotion or unrelated")
	}
	item, err := received(ctx, written)
	if err != nil {
		return nil, err
	}
	if desk.Text(item, "status") == converted {
		return nil, refused("status", "the message already became a ticket")
	}
	id := desk.ID(item, "id")
	return after(ctx, id, save(ctx, id, record.Values{"category": category, "status": notTicket, "reason": byHand}))
}

func dismiss(ctx context.Context, written string) (record.Values, error) {
	item, err := received(ctx, written)
	if err != nil || desk.Text(item, "status") == converted {
		return item, err
	}
	id := desk.ID(item, "id")
	return after(ctx, id, save(ctx, id, record.Values{"status": dismissed}))
}

func answerSenders(w http.ResponseWriter, r *http.Request) error {
	if err := access.Require(r.Context(), tickets.Triage); err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(allSenders(r.Context()))
}

func allSenders(ctx context.Context) ([]senderRule, error) {
	known, err := senders(ctx)
	return append([]senderRule{}, known...), err
}

func answerSaveSender(w http.ResponseWriter, r *http.Request) error {
	input, err := httpapi.Body[senderInput](w, r)
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(saveSender(r.Context(), &input))
}

func saveSender(ctx context.Context, input *senderInput) ([]senderRule, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.RequireOrganization(tickets.Triage); err != nil {
		return nil, err
	}
	if !validPattern(input.Pattern) {
		return nil, refused("pattern", "must be an address, a phone number or @domain")
	}
	if input.Verdict != allow && input.Verdict != block {
		return nil, refused("verdict", "must be allow or block")
	}
	var author *string
	if !scope.IsSystem() {
		author = &scope.UserID
	}
	pattern := strings.ToLower(strings.TrimSpace(input.Pattern))
	if err := keepSender(ctx, pattern, input.Verdict, author); err != nil {
		return nil, err
	}
	if input.Verdict == block {
		if err := dismissFrom(ctx, pattern); err != nil {
			return nil, err
		}
	}
	return allSenders(ctx)
}

func dismissFrom(ctx context.Context, pattern string) error {
	pending, err := pendingFrom(ctx, pattern)
	if err != nil {
		return err
	}
	for _, id := range pending {
		if err := save(ctx, id, record.Values{"status": dismissed}); err != nil {
			return err
		}
	}
	return nil
}

func answerDropSender(w http.ResponseWriter, r *http.Request) error {
	scope, err := access.From(r.Context())
	if err != nil {
		return err
	}
	if err := scope.RequireOrganization(tickets.Triage); err != nil {
		return err
	}
	removed, err := dropSender(r.Context(), r.PathValue("id"))
	if err == nil && !removed {
		err = desk.Missing(NotFound, "sender rule not found")
	}
	return httpapi.Done(w, err)
}
