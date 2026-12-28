package lines

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"
)

func number(written string) decimal.Decimal { return decimal.RequireFromString(written) }

func TestAmounts(t *testing.T) {
	line := Line{Quantity: number("3"), UnitPrice: number("33.335"), DiscountKind: Percent, DiscountValue: number("10"), TaxPercent: number("18")}
	found, err := line.Amounts()
	if err != nil || Money(found.Gross) != "100.01" || Money(found.Discount) != "10.00" || Money(found.Net) != "90.01" || Money(found.Tax) != "16.20" || Money(found.Total) != "106.21" {
		t.Errorf("%+v, %v", found, err)
	}
	line.DiscountKind, line.DiscountValue = Fixed, number("500")
	if found, _ := line.Amounts(); !found.Total.IsZero() {
		t.Errorf("a discount larger than the line leaves %s", found.Total)
	}
	for _, wrong := range []struct {
		change   func(*Line)
		expected error
	}{
		{func(l *Line) { l.DiscountKind, l.DiscountValue = Percent, number("101") }, ErrPercentOutOfRange},
		{func(l *Line) { l.TaxPercent = number("-1") }, ErrTaxOutOfRange},
		{func(l *Line) { l.Quantity = decimal.Zero }, ErrTooLarge},
		{func(l *Line) { l.UnitPrice = number("1e16") }, ErrTooLarge},
	} {
		changed := line
		wrong.change(&changed)
		if _, err := changed.Amounts(); !errors.Is(err, wrong.expected) {
			t.Errorf("%v instead of %v", err, wrong.expected)
		}
	}
}

func TestParse(t *testing.T) {
	for written, expected := range map[string]int{"12": 12, " 6.0 ": 6, "600": 600, "0": 0, "601": 0, "1.5": 0, "x": 0} {
		if months, ok := ParseTerm(written); months != expected || ok != (expected > 0) {
			t.Errorf("%q: %d", written, months)
		}
	}
	if value, ok := ParseMoney(" 1e3 "); !ok || Money(value) != "1000.00" {
		t.Errorf("money: %s", value)
	}
	if _, ok := ParseMoney("-1"); ok {
		t.Error("a negative amount was accepted")
	}
	if value, ok := NormalizeQuantity(number("1.23455")); !ok || value.String() != "1.2346" {
		t.Errorf("quantity: %s", value)
	}
}
