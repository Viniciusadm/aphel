package line_items

import (
	"encoding/json"
	"slices"
	"testing"

	lines "aphel/contracts/line_items"
	"aphel/fault"
	"aphel/payload"

	"github.com/shopspring/decimal"
)

const product = "01a2bb2d-dffd-7241-917c-dce6b4cd7409"

var catalog = map[string]lines.CatalogItem{product: {
	ID: product, Name: "Plano", Unit: new("mês"), Currency: "BRL", Price: decimal.RequireFromString("99.90"),
	Recurrence: lines.Monthly, TermMonths: new(12), Active: true,
}}

func read(t *testing.T, body string) Request {
	t.Helper()
	var request Request
	if err := payload.Decode(json.RawMessage(body), &request); err != nil {
		t.Fatal(err)
	}
	return request
}

func TestProductFillsWhatWasNotWritten(t *testing.T) {
	request := read(t, `{"product_id":"`+product+`","quantity":"2","discount_type":"percent","discount_value":10}`)
	line, err := request.resolve(nil, "BRL", catalog)
	if err != nil {
		t.Fatal(err)
	}
	amounts, err := line.Amounts()
	if line.Name != "Plano" || line.Recurrence != lines.Monthly || *line.TermMonths != 12 || err != nil || lines.Money(amounts.Total) != "179.82" {
		t.Errorf("got %+v %+v %v", line, amounts, err)
	}
	other := read(t, `{"name":"Plano especial","recurrence":"none"}`)
	if line, err = other.resolve(&line, "BRL", nil); err != nil || line.Name != "Plano especial" || line.TermMonths != nil || line.ProductID == nil {
		t.Errorf("got %+v %v", line, err)
	}
}

func TestInvalidRequests(t *testing.T) {
	for body, wanted := range map[string][]string{
		`{}`:                                                               {"name"},
		`{"name":"x","quantity":0}`:                                        {"quantity"},
		`{"name":"x","quantity":"1.00001"}`:                                {"quantity"},
		`{"name":"x","unit_price":"1.001"}`:                                {"unit_price"},
		`{"name":"x","unit_price":-1}`:                                     {"unit_price"},
		`{"name":"x","tax_percent":101}`:                                   {"tax_percent"},
		`{"name":"x","term_months":0,"recurrence":"monthly"}`:              {"term_months"},
		`{"name":"x","discount_type":"percent","discount_value":101}`:      {"discount_value"},
		`{"product_id":"nada"}`:                                            {"product_id", "name"},
		`{"name":"x","product_id":"01a2bb2d-dffd-7241-917c-dce6b4cd7400"}`: {"product_id"},
	} {
		request := read(t, body)
		_, err := request.resolve(nil, "BRL", catalog)
		var fields []string
		if known := fault.From(err); known != nil {
			for _, problem := range known.Fields {
				fields = append(fields, problem.Field)
			}
		}
		if !slices.Equal(fields, wanted) {
			t.Errorf("%s refused %v, wanted %v", body, fields, wanted)
		}
	}
	request := read(t, `{"product_id":"`+product+`"}`)
	if _, err := request.resolve(nil, "USD", catalog); fault.From(err).Code != codeCurrencyMismatch {
		t.Errorf("got %v", err)
	}
}

func TestCopiedLinesKeepTheirValues(t *testing.T) {
	line := lines.Line{ProductID: new(product), Name: "Plano", Quantity: decimal.RequireFromString("1.5"), UnitPrice: decimal.NewFromInt(10),
		DiscountKind: lines.NoDiscount, TaxPercent: decimal.NewFromInt(5), Recurrence: lines.Yearly, TermMonths: new(24)}
	request := requestOf(&line, false)
	copied, err := request.resolve(nil, "BRL", nil)
	if err != nil || copied.ProductID != nil || *copied.TermMonths != 24 || !copied.Quantity.Equal(line.Quantity) || !copied.TaxPercent.Equal(line.TaxPercent) {
		t.Errorf("got %+v %v", copied, err)
	}
}

func TestSectionMode(t *testing.T) {
	for written, wanted := range map[string]bool{"items": true, " manual ": true, "soma": false} {
		if _, valid := (content{AmountMode: &written}).mode(); valid != wanted {
			t.Errorf("%q valid: %v", written, valid)
		}
	}
}
