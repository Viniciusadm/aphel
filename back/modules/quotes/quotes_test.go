package quotes

import (
	"errors"
	"testing"
	"time"

	"aphel/clock"
	"aphel/contracts/approvals"
	lines "aphel/contracts/line_items"
	"aphel/fault"

	"github.com/shopspring/decimal"
)

func number(written string) decimal.Decimal { return decimal.RequireFromString(written) }

func TestTotalsShareTheDiscountOfTheQuote(t *testing.T) {
	rows := []item{
		{Name: "A", Quantity: number("3"), UnitPrice: number("33.33"), DiscountKind: lines.Percent, DiscountValue: number("10"), TaxPercent: number("5")},
		{Name: "B", Quantity: number("1"), UnitPrice: number("50"), DiscountKind: lines.NoDiscount},
	}
	q := &quote{DiscountKind: lines.Fixed, DiscountValue: number("20")}
	counted, err := q.add(rows)
	if err != nil {
		t.Fatal(err)
	}
	if shared := rows[0].Share.Add(rows[1].Share); !shared.Equal(number("20")) || !counted.discount.Equal(shared) {
		t.Errorf("shared %s of %s", shared, counted.discount)
	}
	if sum := rows[0].Total.Add(rows[1].Total); !sum.Equal(q.Total) {
		t.Errorf("items add up to %s and the quote to %s", sum, q.Total)
	}
	if !q.Subtotal.Sub(q.DiscountTotal).Add(q.TaxTotal).Equal(q.Total) {
		t.Errorf("%s - %s + %s != %s", q.Subtotal, q.DiscountTotal, q.TaxTotal, q.Total)
	}
	ten := number("10")
	if !counted.exceed(rows, &ten) || counted.exceed(rows, nil) {
		t.Error("the discount limit is not respected")
	}
}

func TestDiscountNeverExceedsTheItems(t *testing.T) {
	rows := []item{{Name: "A", Quantity: number("1"), UnitPrice: number("10"), DiscountKind: lines.NoDiscount}}
	q := &quote{DiscountKind: lines.Fixed, DiscountValue: number("20")}
	if _, err := q.add(rows); err == nil && q.Total.IsNegative() {
		t.Errorf("total %s", q.Total)
	}
}

func TestStateOfThePublicPage(t *testing.T) {
	today := clock.DayOf(time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC))
	before := clock.Day{Time: today.AddDate(0, 0, -1)}
	for name, known := range map[publicState]quote{
		stateOpen:       {Current: true, Status: sent, ValidUntil: &today},
		stateExpired:    {Current: true, Status: sent, ValidUntil: &before},
		stateAccepted:   {Current: true, Status: accepted, ValidUntil: &before},
		stateRejected:   {Current: true, Status: rejected},
		stateSuperseded: {Status: sent},
	} {
		if state := known.state(today); state != name {
			t.Errorf("%s instead of %s", state, name)
		}
	}
	if stateOpen.closed() != nil || !fault.Is(stateExpired.closed(), codeExpired) || !fault.Is(stateRejected.closed(), "quote_closed") {
		t.Error("wrong refusals")
	}
}

func TestOnlyOpenVersionsAreEditable(t *testing.T) {
	for code, known := range map[string]quote{
		codeNotCurrent: {Status: drafting}, "approval_pending": {Current: true, Status: pending}, "quote_not_editable": {Current: true, Status: sent},
	} {
		if err := known.editable(); !fault.Is(err, code) {
			t.Errorf("%s: %v", code, err)
		}
	}
	if err := (&quote{Current: true, Status: approved}).editable(); err != nil {
		t.Error(err)
	}
}

func TestSignature(t *testing.T) {
	first, second := signer("0123456789abcdef0123456789abcdef"), signer("another key with thirty two byte")
	content := []byte("0123456789abcdef")
	if len(first.sign(content)) != signatureSize || string(first.sign(content)) == string(second.sign(content)) {
		t.Error("the signature does not depend on the key")
	}
}

func TestBodyOfTheLetter(t *testing.T) {
	const link = "https://a.test/quote/x?a=1&b=2"
	const anchor = `<a href="https://a.test/quote/x?a=1&amp;b=2">https://a.test/quote/x?a=1&amp;b=2</a>`
	blank, placed, plain := " ", "<p>{{quote_link}}</p>", "<p>Oi</p>"
	for written, wanted := range map[*string]string{
		nil: "<p>Segue a cotação para sua análise:</p><p>" + anchor + "</p>", &blank: "<p>Segue a cotação para sua análise:</p><p>" + anchor + "</p>",
		&placed: "<p>" + anchor + "</p>", &plain: "<p>Oi</p><p>" + anchor + "</p>",
	} {
		if body := bodyWith(written, link); body != wanted {
			t.Errorf("%s", body)
		}
	}
}

func TestPrintedValues(t *testing.T) {
	for wanted, written := range map[string]string{
		"R$ 1.234.567,80": priced(number("1234567.8"), "brl"), "-US$ 12,00": priced(number("-12"), "USD"), "CHF 0,50": priced(number("0.5"), "CHF"),
		"1.000": grouped(number("1000"), 0, 4), "2,125": grouped(number("2.1250"), 0, 4),
	} {
		if written != wanted {
			t.Errorf("%s instead of %s", written, wanted)
		}
	}
	if name := fileName(&quote{Number: 3, Version: 2, Title: " Proposta: Ação & Cia! "}); name != "cotacao-3-v2-proposta-a-o-cia.pdf" {
		t.Error(name)
	}
	if name := fileName(&quote{Number: 3, Version: 1, Title: "çã"}); name != "cotacao-3-v1.pdf" {
		t.Error(name)
	}
}

func TestSyncFailureText(t *testing.T) {
	if failure := failed("items_failed", fault.New(fault.Conflict, "x_y", "refused")); *failure.text() != "items_failed: refused (x_y)" {
		t.Error(*failure.text())
	}
	if failure := failed("items_failed", fault.Field("bad", "a", "b")); failure.code == nil || *failure.code != "validation_error" {
		t.Errorf("%v", failure.code)
	}
	if expected(errors.New("database is away")) || (*syncFailure)(nil).text() != nil {
		t.Error("an unexpected failure must be tried again")
	}
}

func TestAnOldRejectionDoesNotHoldTheQuote(t *testing.T) {
	submitted := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	before, after := submitted.Add(-time.Hour), submitted.Add(time.Hour)
	q := &quote{Status: pending, UpdatedAt: clock.Moment{Time: submitted}}
	request := func(state approvals.Status, resolved *time.Time) approvals.Request {
		return approvals.Request{Moment: approvals.QuoteSend, Status: state, ResolvedAt: resolved}
	}
	if waiting, refused := q.undecided([]approvals.Request{request(approvals.Approved, &after), request(approvals.Rejected, &before)}); waiting || refused {
		t.Error("the rejection of an earlier submission still counts")
	}
	if waiting, refused := q.undecided([]approvals.Request{request(approvals.Pending, nil), request(approvals.Rejected, &after)}); !waiting || !refused {
		t.Error("the requests of this submission do not count")
	}
}
