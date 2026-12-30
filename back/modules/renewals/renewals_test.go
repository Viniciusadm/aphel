package renewals

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"aphel/contracts/deals"
	lines "aphel/contracts/line_items"
	"aphel/contracts/workflow"
	"aphel/portable"
)

func day(written string) *time.Time {
	known, _ := time.Parse(time.DateOnly, written)
	return &known
}

func TestTitleKeepsTheLimitOfDeals(t *testing.T) {
	if got := titleOf(usualPrefix, "Contrato"); got != "Renovação: Contrato" {
		t.Fatal(got)
	}
	long := titleOf(usualPrefix, strings.Repeat("ç", deals.LongestTitle-len([]rune(usualPrefix))-1)+" fim")
	if utf8.RuneCountInString(long) != deals.LongestTitle-1 || strings.HasSuffix(long, " ") {
		t.Fatal(utf8.RuneCountInString(long))
	}
}

func TestCreationFollowsTheOriginal(t *testing.T) {
	amount, owner := decimal.NewFromInt(90), "dono"
	source := &original{id: "a", title: "Contrato", currency: "BRL", amount: &amount, contractEnd: day("2026-12-31"), ownerID: &owner}
	chosen := &settings{TargetPipelineID: "p", TargetStageID: "s", Owner: originalOwner}
	kept := chosen.creation(source, nil)
	if !kept.Amount.Equal(amount) || *kept.OwnerID != owner || !kept.ContractStart.Equal(*day("2027-01-01")) || !kept.ExpectedClose.Equal(*day("2026-12-31")) || kept.OriginalID != "a" {
		t.Fatalf("%+v", kept)
	}
	chosen.Owner = noOwner
	summed := chosen.creation(source, []lines.Item{{Total: decimal.NewFromInt(10)}, {Total: decimal.NewFromInt(5)}})
	if !summed.Amount.Equal(decimal.NewFromInt(15)) || summed.OwnerID != nil {
		t.Fatalf("%+v", summed)
	}
	source.contractEnd = nil
	if open := chosen.creation(source, nil); open.ContractStart != nil || open.ExpectedClose != nil {
		t.Fatalf("%+v", open)
	}
}

func TestPackageProblems(t *testing.T) {
	around := &surroundings{names: map[string]string{"1": "Vendas"}, keys: map[string]string{"1": "vendas"}}
	packaged := map[string]*workflow.PackagePipeline{"novo": {Key: "novo", Stages: []workflow.PackageStage{{Key: "entrada", Kind: string(workflow.Open)}, {Key: "ganho", Kind: "won"}}}}
	entry := func(change func(*packageRenewal)) *packageRenewal {
		written := &packageRenewal{Pipeline: "vendas", TargetPipeline: "novo", TargetStage: "entrada"}
		written.Defaults()
		change(written)
		return written
	}
	cases := map[string]*packageRenewal{
		"":                                   entry(func(*packageRenewal) {}),
		"unknown_pipeline":                   entry(func(p *packageRenewal) { p.Pipeline = "x" }),
		"unknown_stage":                      entry(func(p *packageRenewal) { p.TargetStage = "ganho" }),
		"invalid_days_before":                entry(func(p *packageRenewal) { p.DaysBefore = mostDays + 1 }),
		"invalid_title_prefix invalid_owner": entry(func(p *packageRenewal) { p.Prefix, p.Owner = strings.Repeat("ç", longestPrefix+1), "x" }),
	}
	for expected, written := range cases {
		var issues portable.Issues
		around.check(written, "0.", packaged, map[string]bool{}, &issues)
		codes := make([]string, len(issues))
		for index := range issues {
			codes[index] = issues[index].Code
		}
		if got := strings.Join(codes, " "); got != expected {
			t.Errorf("%q: %q", expected, got)
		}
	}
	var issues portable.Issues
	around.check(entry(func(*packageRenewal) {}), "1.", packaged, map[string]bool{"vendas": true}, &issues)
	if len(issues) != 1 || issues[0].Code != "duplicated_key" || issues[0].Path != "1.pipeline" {
		t.Fatalf("%+v", issues)
	}
}
