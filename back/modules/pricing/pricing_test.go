package pricing

import (
	"slices"
	"testing"

	"aphel/clock"
	lines "aphel/contracts/line_items"
	contract "aphel/contracts/pricing"
	"aphel/fault"
	"aphel/portable"

	"github.com/shopspring/decimal"
)

const (
	kit   = "01a2bb2d-dffd-7241-917c-000000000001"
	first = "01a2bb2d-dffd-7241-917c-000000000002"
	other = "01a2bb2d-dffd-7241-917c-000000000003"
)

func number(text string) decimal.Decimal { return decimal.RequireFromString(text) }

func day(text string) *clock.Day {
	parsed, _ := clock.ParseDay(text)
	return &parsed
}

func TestTierForPicksTheHighestReachedMinimum(t *testing.T) {
	entries := []entry{{productID: first, minQuantity: number("5"), unitPrice: number("80")}, {productID: first, minQuantity: number("2"), unitPrice: number("90")},
		{productID: other, minQuantity: number("1"), unitPrice: number("1")}}
	for quantity, wanted := range map[string]string{"1": "90", "2": "90", "4.9": "90", "5": "80", "100": "80"} {
		if tier := tierFor(entries, first, number(quantity)); tier.unitPrice.String() != wanted {
			t.Errorf("%s costs %s, wanted %s", quantity, tier.unitPrice, wanted)
		}
	}
	if tierFor(entries, kit, number("1")) != nil {
		t.Error("a product without prices has no tier")
	}
}

func TestPercentages(t *testing.T) {
	for written, wanted := range map[string]string{"15": "15", " 7.50 ": "7.5", "0": "0", "100": "100", "100.01": "", "1.005": "", "-1": "", "x": ""} {
		if got, valid := percentOf(written); got != wanted || valid != (wanted != "") {
			t.Errorf("%q became %q %v", written, got, valid)
		}
	}
}

func TestValidityPeriod(t *testing.T) {
	list := List{Active: true, ValidFrom: day("2026-01-10"), ValidTo: day("2026-01-20")}
	for written, wanted := range map[string]bool{"2026-01-09": false, "2026-01-10": true, "2026-01-20": true, "2026-01-21": false} {
		if list.validOn(*day(written)) != wanted {
			t.Errorf("%s valid: %v", written, !wanted)
		}
	}
	list.Active = false
	if list.validOn(*day("2026-01-15")) {
		t.Error("an inactive list is never valid")
	}
}

func TestCandidatesPreferTheLatestStart(t *testing.T) {
	known := []candidate{{List: &List{Name: "always"}}, {List: &List{Name: "late", ValidFrom: day("2026-02-01")}}, {List: &List{Name: "early", ValidFrom: day("2026-01-01")}}}
	slices.SortStableFunc(known, func(left, right candidate) int { return right.compare(left) })
	if known[0].Name != "late" || known[2].Name != "always" {
		t.Errorf("got %s, %s, %s", known[0].Name, known[1].Name, known[2].Name)
	}
}

func TestBundleRequestProblems(t *testing.T) {
	var problems fault.Problems
	request := bundleRequest{Pricing: contract.Sum, Components: []componentRequest{
		{first, "2"}, {first, 1}, {kit, 1}, {"x", 0}, {other, "0.5"},
	}}
	parsed := request.read(&lines.CatalogItem{ID: kit}, &problems)
	if len(parsed.components) != 2 || parsed.components[1].position != 4 {
		t.Errorf("kept %+v", parsed.components)
	}
	var fields []string
	for _, problem := range problems {
		fields = append(fields, problem.Field)
	}
	if !slices.Equal(fields, []string{"components.1.product_id", "components.2.product_id", "components.3.product_id", "components.3.quantity"}) {
		t.Errorf("got %v", fields)
	}
}

func TestSamePricesHaveTheSameSignature(t *testing.T) {
	before := []entry{{productID: first, minQuantity: number("1.0000"), unitPrice: number("10.00")}, {productID: other, minQuantity: number("2"), unitPrice: number("3")}}
	after := []entry{{productID: other, minQuantity: number("2.0"), unitPrice: number("3.00")}, {productID: first, minQuantity: number("1"), unitPrice: number("10")}}
	if !slices.Equal(signatures(before), signatures(after)) {
		t.Errorf("%v differs from %v", signatures(before), signatures(after))
	}
}

func TestPackageChecks(t *testing.T) {
	var issues portable.Issues
	content := []packageList{
		{Key: "a", Name: "A", Currency: "BRL", Default: true, ValidFrom: new("2026-02-01"), ValidTo: new("2026-01-01"),
			Items: []packageItem{{Code: "P", UnitPrice: "1"}, {Code: " P ", UnitPrice: "x", MinQuantity: new("1.0")}, {UnitPrice: "1", MinQuantity: new("0")}}},
		{Key: "a", Name: " ", Currency: "brl", Default: true, ValidTo: new("nunca")},
	}
	if err := checkLists(t.Context(), nil, content, &issues); err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, issue := range issues {
		codes = append(codes, issue.Code)
	}
	wanted := []string{"invalid_period", "invalid_price", "duplicated_tier", "invalid_product_code", "invalid_quantity", "duplicated_key", "invalid_name", "duplicated_default", "invalid_date"}
	if !slices.Equal(codes, wanted) {
		t.Errorf("got %v", codes)
	}
}
