package quotes

import (
	"context"
	"fmt"
	"unicode/utf8"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	lines "aphel/contracts/line_items"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/organization"
	"aphel/text"
)

type publicState string

const (
	stateOpen       publicState = "open"
	stateAccepted   publicState = "accepted"
	stateRejected   publicState = "rejected"
	stateExpired    publicState = "expired"
	stateSuperseded publicState = "superseded"

	longestReason = 2_000
	longestAgent  = 512
)

type publicBrand struct {
	Name  string  `json:"name"`
	Color *string `json:"primary_color"`
}

type publicQuote struct {
	Organization    publicBrand    `json:"organization"`
	State           publicState    `json:"state"`
	Number          int64          `json:"number"`
	Version         int64          `json:"version"`
	Title           string         `json:"title"`
	Currency        string         `json:"currency"`
	ValidUntil      *clock.Day     `json:"valid_until"`
	Terms           *string        `json:"terms"`
	Notes           *string        `json:"notes"`
	Items           []itemContent  `json:"items"`
	Subtotal        string         `json:"subtotal"`
	ItemsDiscount   string         `json:"items_discount"`
	DiscountKind    lines.Discount `json:"discount_type"`
	DiscountValue   string         `json:"discount_value"`
	TotalDiscount   string         `json:"total_discount"`
	Discount        string         `json:"discount_total"`
	Tax             string         `json:"tax_total"`
	Total           string         `json:"total"`
	OwnerName       *string        `json:"owner_name"`
	OwnerEmail      *string        `json:"owner_email"`
	ContactName     *string        `json:"contact_name"`
	CompanyName     *string        `json:"company_name"`
	SentAt          *clock.Moment  `json:"sent_at"`
	AcceptedAt      *clock.Moment  `json:"accepted_at"`
	AcceptedName    *string        `json:"accepted_name"`
	RejectedAt      *clock.Moment  `json:"rejected_at"`
	RejectionReason *string        `json:"rejection_reason"`
}

type publicAccept struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type publicReject struct {
	Reason *string `json:"reason"`
}

func (q *quote) state(today clock.Day) publicState {
	switch {
	case !q.Current:
		return stateSuperseded
	case q.Status == accepted:
		return stateAccepted
	case q.Status == rejected:
		return stateRejected
	case q.Status == expired, q.Status == sent && q.lapsed(today):
		return stateExpired
	case q.Status == sent:
		return stateOpen
	}
	return stateSuperseded
}

func (s publicState) closed() error {
	switch s {
	case stateOpen:
		return nil
	case stateSuperseded:
		return fault.New(fault.Conflict, "quote_superseded", "this quote was replaced by a newer version")
	case stateExpired:
		return fault.New(fault.Conflict, codeExpired, "this quote is no longer valid")
	}
	return fault.New(fault.Conflict, "quote_closed", "this quote was already answered")
}

type people struct {
	owner            *person
	contact, company *string
}

func (q *quote) people(ctx context.Context) (found people, err error) {
	if found.owner, err = ownerOf(ctx, q.OwnerID); err != nil {
		return found, err
	}
	if found.contact, err = titleOf(ctx, crm.Contact, q.ContactID); err != nil {
		return found, err
	}
	found.company, err = titleOf(ctx, crm.Company, q.CompanyID)
	return found, err
}

func (q *quote) public(ctx context.Context, state publicState) (*publicQuote, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := readItems(ctx, q.ID)
	if err != nil {
		return nil, err
	}
	around, err := q.people(ctx)
	if err != nil {
		return nil, err
	}
	counted := q.recount(rows)
	shown := &publicQuote{
		Organization: publicBrand{profile.Name, profile.PrimaryColor}, State: state, Number: q.Number, Version: q.Version, Title: q.Title, Currency: q.Currency,
		ValidUntil: q.ValidUntil, Terms: q.Terms, Notes: q.Notes, Items: make([]itemContent, len(rows)), Subtotal: lines.Money(q.Subtotal),
		ItemsDiscount: lines.Money(counted.itemsDiscount), DiscountKind: q.DiscountKind, DiscountValue: lines.Money(q.DiscountValue),
		TotalDiscount: lines.Money(counted.discount), Discount: lines.Money(q.DiscountTotal), Tax: lines.Money(q.TaxTotal), Total: lines.Money(q.Total),
		ContactName: around.contact, CompanyName: around.company, SentAt: q.SentAt, AcceptedAt: q.AcceptedAt, AcceptedName: q.AcceptedName, RejectedAt: q.RejectedAt,
		RejectionReason: q.RejectionReason,
	}
	if around.owner != nil {
		shown.OwnerName, shown.OwnerEmail = &around.owner.name, &around.owner.email
	}
	for index := range rows {
		shown.Items[index] = rows[index].content()
	}
	return shown, nil
}

func view(ctx context.Context, token string) (*publicQuote, error) {
	known, err := fromToken(ctx, token)
	if err != nil {
		return nil, err
	}
	day, err := today(ctx)
	if err != nil {
		return nil, err
	}
	state := known.state(day)
	if state == stateOpen && known.ViewedAt == nil {
		if err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			locked, err := lock(ctx, tx, known.ID)
			if err != nil || locked.ViewedAt != nil {
				return err
			}
			locked.ViewedAt = &clock.Moment{Time: clock.Now()}
			if err := quotes.Update(ctx, tx, locked); err != nil {
				return err
			}
			known = locked
			return locked.report(ctx, tx, "quote.viewed", nil, nil)
		}); err != nil {
			return nil, err
		}
	}
	return known.public(ctx, state)
}

func answered(ctx context.Context, token string, state publicState, apply func(context.Context, *database.Tx, *quote) error) (*publicQuote, error) {
	known, err := fromToken(ctx, token)
	if err != nil {
		return nil, err
	}
	day, err := today(ctx)
	if err != nil {
		return nil, err
	}
	if err := known.state(day).closed(); err != nil {
		return nil, err
	}
	if err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if known, err = lock(ctx, tx, known.ID); err != nil {
			return err
		}
		if err := known.state(day).closed(); err != nil {
			return err
		}
		return apply(asSystem(ctx, change.From(ctx).IP), tx, known)
	}); err != nil {
		return nil, err
	}
	return known.public(ctx, state)
}

func acceptAsGuest(ctx context.Context, token string, request *publicAccept, agent *string) (*publicQuote, error) {
	var problems fault.Problems
	name := chosen(&request.Name)
	if name == "" || utf8.RuneCountInString(name) > longestName {
		problems.Check("name", nameProblem)
	}
	address, refused := field.NormalizeEmail(request.Email)
	if refused != nil {
		problems.Check("email", refused.Error())
	}
	if err := problems.Failure(invalidAcceptance); err != nil {
		return nil, err
	}
	return answered(ctx, token, stateAccepted, func(ctx context.Context, tx *database.Tx, known *quote) error {
		known.AcceptedIP, known.AcceptedAgent = change.From(ctx).IP, agent
		if agent != nil {
			known.AcceptedAgent = new(text.Cut(*agent, longestAgent))
		}
		return known.accept(ctx, tx, name, address, map[string]any{"accepted_by_name": name, "accepted_by_email": address, "requested_by": known.OwnerID})
	})
}

func rejectAsGuest(ctx context.Context, token string, request *publicReject) (*publicQuote, error) {
	reason := request.Reason
	if chosen(reason) == "" {
		reason = nil
	} else if reason = new(chosen(reason)); utf8.RuneCountInString(*reason) > longestReason {
		return nil, fault.Field("invalid rejection", "reason", fmt.Sprintf("must have at most %d characters", longestReason))
	}
	return answered(ctx, token, stateRejected, func(ctx context.Context, tx *database.Tx, known *quote) error {
		now := clock.Moment{Time: clock.Now()}
		known.RejectedAt, known.RejectionReason = &now, reason
		if err := known.store(ctx, tx, rejected, now); err != nil {
			return err
		}
		extra := map[string]any{"reason": reason, "requested_by": known.OwnerID}
		if err := known.record(ctx, tx, "quote.rejected", extra, became(sent, rejected)); err != nil {
			return err
		}
		return known.tellDeal(ctx, tx, "deal.quote_rejected", extra)
	})
}
