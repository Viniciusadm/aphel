package money

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestCode(t *testing.T) {
	for written, valid := range map[string]bool{" usd ": true, "US": false, "US1": false, "ção": false, "": false} {
		if _, known := Code(written); known != valid {
			t.Error(written)
		}
	}
}

func TestDivide(t *testing.T) {
	for _, known := range [][3]string{{"1", "5", "0.2"}, {"1", "3", "0.3333333333333333333333333333"}, {"100", "3", "33.333333333333333333333333333"}, {"10", "4", "2.5"}} {
		answer, divided := Divide(decimal.RequireFromString(known[0]), decimal.RequireFromString(known[1]))
		if !divided || answer.String() != known[2] {
			t.Error(known, answer)
		}
	}
	if _, divided := Divide(decimal.NewFromInt(1), decimal.Zero); divided {
		t.Error("divided by zero")
	}
}

func TestToday(t *testing.T) {
	late := time.Date(2026, 5, 2, 1, 0, 0, 0, time.UTC)
	if day := Today("America/Sao_Paulo", late).String(); day != "2026-05-01" {
		t.Error(day)
	}
	if day := Today("nowhere", late).String(); day != "2026-05-02" {
		t.Error(day)
	}
}

func TestTextKeepsTheWrittenPlaces(t *testing.T) {
	rate, _ := Divide(decimal.RequireFromString("5.0000000000"), decimal.NewFromInt(1))
	if text := Text(Convert(decimal.NewFromInt(100), rate)); text != "500.00" {
		t.Error(text)
	}
	for written, text := range map[string]string{"100.50": "100.50", "1e2": "100", "7": "7"} {
		if known := Text(decimal.RequireFromString(written)); known != text {
			t.Error(written, known)
		}
	}
}
