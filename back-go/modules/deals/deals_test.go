package deals

import (
	"context"
	"reflect"
	"testing"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/files"
	"aphel/record"

	"github.com/shopspring/decimal"
)

const (
	sales     = "01900000-0000-7000-8000-000000000001"
	partners  = "01900000-0000-7000-8000-000000000002"
	first     = "01900000-0000-7000-8000-000000000011"
	second    = "01900000-0000-7000-8000-000000000012"
	retired   = "01900000-0000-7000-8000-000000000013"
	gained    = "01900000-0000-7000-8000-000000000014"
	missed    = "01900000-0000-7000-8000-000000000015"
	elsewhere = "01900000-0000-7000-8000-000000000021"
	price     = "01900000-0000-7000-8000-000000000031"
	old       = "01900000-0000-7000-8000-000000000032"
)

type memory struct {
	workflow.Catalog
	pipelines []workflow.Pipeline
	stages    []workflow.PipelineStage
	reasons   []workflow.Reason
}

func (m *memory) Pipelines(context.Context, string) ([]workflow.Pipeline, error) {
	return m.pipelines, nil
}

func (m *memory) Pipeline(_ context.Context, id string) (*workflow.Pipeline, error) {
	for index := range m.pipelines {
		if m.pipelines[index].ID == id {
			return &m.pipelines[index], nil
		}
	}
	return nil, nil
}

func (m *memory) DefaultPipeline(context.Context, string) (*workflow.Pipeline, error) {
	return &m.pipelines[0], nil
}

func (m *memory) Stages(_ context.Context, pipelines ...string) (found []workflow.PipelineStage, err error) {
	for _, stage := range m.stages {
		if stage.PipelineID == pipelines[0] {
			found = append(found, stage)
		}
	}
	return found, nil
}

func (m *memory) Stage(_ context.Context, id string) (*workflow.PipelineStage, error) {
	for index := range m.stages {
		if m.stages[index].ID == id {
			return &m.stages[index], nil
		}
	}
	return nil, nil
}

func (m *memory) LostReason(_ context.Context, id string) (*workflow.Reason, error) {
	for index := range m.reasons {
		if m.reasons[index].ID == id {
			return &m.reasons[index], nil
		}
	}
	return nil, nil
}

func known() *memory {
	stage := func(id, pipeline string, position int, kind workflow.Kind, active bool) workflow.PipelineStage {
		return workflow.PipelineStage{ID: id, PipelineID: pipeline, Name: id, Position: position, Kind: kind, Active: active}
	}
	return &memory{
		pipelines: []workflow.Pipeline{
			{ID: sales, RecordType: kind, IsDefault: true, Active: true},
			{ID: partners, RecordType: kind, Position: 1, Active: true, TeamIDs: []string{"team"}},
		},
		stages: []workflow.PipelineStage{
			stage(first, sales, 0, workflow.Open, true), stage(second, sales, 1, workflow.Open, true), stage(retired, sales, 2, workflow.Open, false),
			stage(gained, sales, 3, workflow.Done, true), stage(missed, sales, 4, workflow.Canceled, true), stage(elsewhere, partners, 0, workflow.Open, true),
		},
		reasons: []workflow.Reason{{ID: price, Name: "Price", Active: true}, {ID: old, Name: "Old"}},
	}
}

var beginning = record.Values{pipelineField: sales, stageField: first, statusField: open, reasonField: nil}

func ask(old, asked record.Values, scope *access.Scope) *asking {
	d := &details{given: map[string]bool{}, asked: asked}
	for key := range asked {
		d.given[key] = true
	}
	return &asking{d, known(), scope, old}
}

func TestTheStageFollowsFromWhatWasAsked(t *testing.T) {
	ctx, scope := context.Background(), access.System()
	outside := &access.Scope{UserID: "someone"}
	for name, sample := range map[string]struct {
		old, asked record.Values
		scope      *access.Scope
		stage      string
		problem    string
	}{
		"new":                  {nil, record.Values{}, scope, first, ""},
		"new and won":          {nil, record.Values{statusField: won}, scope, gained, ""},
		"unchanged":            {beginning, record.Values{}, scope, "", ""},
		"won":                  {beginning, record.Values{statusField: won}, scope, gained, ""},
		"another pipeline":     {beginning, record.Values{pipelineField: partners}, scope, elsewhere, ""},
		"hidden pipeline":      {beginning, record.Values{pipelineField: partners}, outside, "", pipelineField},
		"hidden stage":         {beginning, record.Values{stageField: elsewhere}, outside, "", stageField},
		"no stage of the kind": {beginning, record.Values{pipelineField: partners, statusField: won}, scope, "", stageField},
		"stage elsewhere":      {beginning, record.Values{pipelineField: partners, stageField: second}, scope, second, pipelineField},
		"other status":         {beginning, record.Values{stageField: gained, statusField: open}, scope, gained, statusField},
		"unknown status":       {beginning, record.Values{statusField: "zz"}, scope, "", statusField},
		"reason while open":    {beginning, record.Values{reasonField: price}, scope, "", reasonField},
	} {
		a := ask(sample.old, sample.asked, sample.scope)
		stage, err := a.stage(ctx)
		if err != nil {
			t.Fatal(name, err)
		}
		id, problem := "", ""
		if stage != nil {
			id = stage.ID
		}
		if len(a.problems) > 0 {
			problem = a.problems[0].Field
		}
		if id != sample.stage || problem != sample.problem {
			t.Errorf("%s: got %q with %v", name, id, a.problems)
		}
	}
}

func TestLosingNeedsAnActiveReason(t *testing.T) {
	losing := &known().stages[4]
	already := record.Values{pipelineField: sales, stageField: missed, statusField: lost, reasonField: old}
	for name, sample := range map[string]struct {
		old, asked record.Values
		reason     string
		note       string
	}{
		"without":          {beginning, record.Values{}, "", ""},
		"with":             {beginning, record.Values{reasonField: price, noteField: " late "}, price, "late"},
		"inactive":         {beginning, record.Values{reasonField: old}, "", ""},
		"inactive but had": {already, record.Values{reasonField: old}, old, ""},
		"kept":             {already, record.Values{noteField: "more"}, old, "more"},
	} {
		a, found := ask(sample.old, sample.asked, access.System()), &target{stage: losing}
		if err := a.losing(context.Background(), found); err != nil {
			t.Fatal(name, err)
		}
		if (found.reason == nil) != (sample.reason == "") || found.reason != nil && found.reason.ID != sample.reason {
			t.Errorf("%s: got %+v", name, found.reason)
		}
		if (found.note == nil) != (sample.note == "") || found.note != nil && *found.note != sample.note {
			t.Errorf("%s: got the note %v", name, found.note)
		}
		if (len(a.problems) > 0) != (sample.reason == "") {
			t.Errorf("%s: got %v", name, a.problems)
		}
	}
}

func TestEnteringAStage(t *testing.T) {
	now, earlier := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	stages := known().stages
	d := &details{after: state{enteredAt: earlier}}
	values := record.Values{}
	d.enter(values, beginning, &target{stage: &stages[3]}, now)
	if !d.stageChanged || !d.statusChanged || values[statusField] != won || !d.after.enteredAt.Equal(now) || !d.after.closedAt.Equal(now) {
		t.Errorf("won: %+v %v", d, values)
	}
	d = &details{after: state{enteredAt: earlier, closedAt: &earlier, note: new("x")}}
	values = record.Values{}
	d.enter(values, record.Values{stageField: missed, statusField: lost}, &target{stage: &stages[0]}, now)
	if d.after.closedAt != nil || d.after.note != nil || values[reasonField] != nil || values[stageField] != first {
		t.Errorf("reopened: %+v %v", d, values)
	}
	d, values = &details{after: state{enteredAt: earlier}}, record.Values{}
	if d.enter(values, beginning, &target{stage: &stages[0]}, now); d.stageChanged || len(values) != 0 {
		t.Errorf("same stage: %+v %v", d, values)
	}
	if d.enter(values, beginning, &target{stage: &stages[2]}, now); len(d.problems) != 1 {
		t.Errorf("inactive stage: %v", d.problems)
	}
}

func TestAmounts(t *testing.T) {
	for written, expected := range map[any]string{nil: "", " ": "", "1.235": "1.24", "1.225": "1.22", 10.5: "10.5", "0": "0"} {
		amount, valid := parseAmount(written)
		if !valid || (amount == nil) != (expected == "") || amount != nil && amount.String() != expected {
			t.Errorf("%v: %v %v", written, amount, valid)
		}
	}
	for _, written := range []any{"-1", "x", "10000000000000000"} {
		if _, valid := parseAmount(written); valid {
			t.Errorf("%v was accepted", written)
		}
	}
}

func TestChangesAreInsertedInOrder(t *testing.T) {
	changes := []change.Field{{Field: "amount"}, {Field: "title"}, {Field: "custom_fields.a"}}
	if got := inserted(changes, "zz", nil, nil); len(got) != 3 {
		t.Errorf("got %v", got)
	}
	names := []string{}
	for _, changed := range inserted(inserted(changes, "lost_reason_note", nil, "a"), "zz", "b", nil) {
		names = append(names, changed.Field)
	}
	if !reflect.DeepEqual(names, []string{"amount", "lost_reason_note", "title", "zz", "custom_fields.a"}) {
		t.Errorf("got %v", names)
	}
}

func TestTheOwnerKeepsTheCreditThatIsLeft(t *testing.T) {
	share := func(id, user, written string) member {
		return member{ID: id, User: files.User{ID: user}, Credit: credit{decimal.RequireFromString(written)}}
	}
	members := []member{share("1", "ana", "30"), share("2", "bento", "12.5")}
	built := newTeam(record.Values{"id": "deal", "owner": map[string]any{"id": "ana", "display_name": "Ana"}}, members)
	if built.Allocated.String() != "42.50" || built.Remaining.String() != "57.50" || built.Owner.Credit.String() != "87.50" {
		t.Errorf("got %+v", built)
	}
	if others := allocated(members, "1"); others.String() != "12.5" {
		t.Errorf("without the first: %v", others)
	}
	if message := creditExceeded(decimal.NewFromInt(30)).Error(); message == "" || fault.From(creditExceeded(decimal.NewFromInt(30))).Details.(map[string]any)["available_percent"] != "70.00" {
		t.Errorf("got %s", message)
	}
}

func TestCredits(t *testing.T) {
	var problems fault.Problems
	if found := parseCredit(" 12.50 ", &problems); found == nil || found.String() != "12.50" || parseCredit(nil, &problems) != nil || len(problems) > 0 {
		t.Errorf("got %v, %v", found, problems)
	}
	for _, written := range []any{"-1", "101", "1.234", "1e1", "x"} {
		problems = nil
		if parseCredit(written, &problems); len(problems) != 1 {
			t.Errorf("%v was accepted", written)
		}
	}
}

func TestForecastPrefersTheChanceOfTheDeal(t *testing.T) {
	amount, stages := total{amount: decimal.NewFromInt(200)}, map[string]int{first: 25}
	for expected, open := range map[string]openTotal{
		"50": {stage: first, total: amount}, "20": {stage: first, probability: new(10), total: amount}, "0": {stage: second, total: amount},
	} {
		if found := open.forecast(stages); found.String() != expected {
			t.Errorf("got %v, expected %s", found, expected)
		}
	}
}

func TestHiddenAmountsLeaveTheWidgets(t *testing.T) {
	data := map[string]any{"open_count": 1, "won_amount": "1", "previous": map[string]any{"won_amount": "1", "won_count": 2}, "stages": []any{map[string]any{"amount": "1", "id": "a"}}}
	withoutAmounts(data)
	if !reflect.DeepEqual(data, map[string]any{"open_count": 1, "previous": map[string]any{"won_count": 2}, "stages": []any{map[string]any{"id": "a"}}}) {
		t.Errorf("got %v", data)
	}
}
