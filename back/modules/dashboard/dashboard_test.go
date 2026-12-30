package dashboard

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"aphel/access"
	"aphel/contracts/configuration"
	"aphel/contracts/dashboard"
	"aphel/fault"
	"aphel/payload"
	"aphel/period"
	"aphel/portable"
)

const team = "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e81"

var sample = &dashboard.Widget{
	Key: "sales.by_stage", Order: new(20), Size: dashboard.Large, Defaults: map[string]any{"limit": 5},
	Normalize:  func(settings *dashboard.Settings) { settings.Integer("limit", 5, 1, 10) },
	References: []dashboard.ReferenceSetting{{Field: "pipeline_id", PackageField: "pipeline", Kind: "workflow.pipeline"}, {Field: "report_id", Kind: "reports.report"}},
}

func arranging() *arranger {
	return &arranger{
		scope: access.NewScope("u", "r", nil), widgets: catalog{sample, {Key: "first", Order: new(10)}, {Key: "hidden"}},
		subjects: func() (*dashboard.Options, error) {
			return &dashboard.Options{Directory: dashboard.Directory{Teams: []dashboard.Team{{ID: team, Name: "Vendas"}}}}, nil
		},
	}
}

func fieldsOf(problems fault.Problems) (found []string) {
	for _, problem := range problems {
		found = append(found, problem.Field)
	}
	return found
}

func TestCursorsAreReadBack(t *testing.T) {
	for _, wrong := range []string{"", "1", "1:", "x:a", "1:a b", "1:" + strings.Repeat("a", 65)} {
		if parseCursor(wrong) != nil {
			t.Errorf("%q was accepted", wrong)
		}
	}
	if found := parseCursor("1767225600000001:abc-1"); found == nil || found.String() != "1767225600000001:abc-1" {
		t.Errorf("%v", found)
	}
}

func TestUsualLayoutFollowsTheOrder(t *testing.T) {
	layout := arranging().usual()
	if len(layout.Widgets) != 2 || layout.Widgets[0].ID != "default-first" || layout.Widgets[1].ID != "default-sales-by-stage" ||
		layout.Widgets[0].Size != dashboard.Medium || layout.Widgets[1].Size != dashboard.Large || layout.Period.Preset != period.Month {
		t.Errorf("%+v", layout)
	}
}

func placed(id, key string, settings any) Widget {
	return Widget{id, key, dashboard.Small, document{settings}}
}

func TestVisibleLayoutDropsWhatIsGone(t *testing.T) {
	seen, err := arranging().visible(&Layout{
		Widgets: []Widget{placed("a", "gone", nil), placed("b", sample.Key, map[string]any{"limit": int64(99)}), placed("c", sample.Key, nil)},
		Period:  Period{Preset: period.Custom}, Subject: &dashboard.SubjectRef{Kind: dashboard.TeamSubject, ID: "x"}, Compare: true,
	})
	if err != nil || len(seen.Widgets) != 2 || seen.Widgets[0].Settings.value.(map[string]any)["limit"] != 5 ||
		seen.Widgets[1].Settings.value.(map[string]any)["limit"] != int64(5) || seen.Period.Preset != period.Month || seen.Subject != nil || !seen.Compare {
		t.Errorf("%+v %v", seen, err)
	}
}

func TestLayoutsAreChecked(t *testing.T) {
	var problems fault.Problems
	_, err := arranging().check(&Layout{
		Widgets: []Widget{
			placed("", "gone", nil), placed("a", sample.Key, nil), placed("a", sample.Key, map[string]any{"limit": int64(0), "zz": true}),
			placed("b", sample.Key, strings.Repeat("x", largestSettings)),
		},
		Period: Period{Preset: period.Custom, From: new("2026-02-01"), To: new("2026-01-01")}, Subject: &dashboard.SubjectRef{Kind: dashboard.TeamSubject, ID: "x"},
	}, &problems)
	expected := []string{"widgets.0.id", "widgets.0.key", "widgets.2.id", "widgets.2.settings.limit", "widgets.2.settings.zz", "widgets.3.settings", "period.to", "subject.id"}
	if found := fieldsOf(problems); err != nil || !slices.Equal(found, expected) {
		t.Errorf("%v %v", found, err)
	}
}

func TestStoredSettingsKeepWholeNumbers(t *testing.T) {
	layout := &Layout{Widgets: []Widget{placed("a", sample.Key, map[string]any{"limit": int64(7)})}, Period: usualPeriod}
	written, err := payload.Encode(layout.stored())
	if err != nil || strings.Contains(string(written), "subject") {
		t.Fatalf("%s %v", written, err)
	}
	read := readLayout(written)
	if read == nil || read.Widgets[0].Settings.value.(map[string]any)["limit"] != int64(7) {
		t.Errorf("%+v", read)
	}
	var again []Widget
	if err := json.Unmarshal([]byte(`[{"id":"a","key":"k","size":"small","settings":{"limit":7}}]`), &again); err != nil || again[0].Settings.value.(map[string]any)["limit"] != int64(7) {
		t.Errorf("%+v %v", again, err)
	}
	if readLayout([]byte(`{"widgets":1}`)) != nil {
		t.Error("a broken layout was read")
	}
}

func TestSettingsTravelByKey(t *testing.T) {
	known := &references{catalog{sample}, map[string]map[string]string{"workflow.pipeline": {team: "vendas"}}}
	written, err := known.exported(t.Context(), []Widget{placed("a", sample.Key, map[string]any{"pipeline_id": team, "report_id": "x", "limit": int64(1)})})
	if err != nil || written[0].Settings["pipeline"] != "vendas" || written[0].Settings["report_id"] != nil || len(written[0].Settings) != 3 {
		t.Fatalf("%+v %v", written, err)
	}
	run := &configuration.Run{Applied: configuration.NewApplied(time.Unix(0, 0))}
	back, err := known.installed(t.Context(), run, written, func(int, string) string { return "id" })
	if settings := back[0].Settings.value.(map[string]any); err != nil || settings["pipeline_id"] != team || settings["pipeline"] != nil {
		t.Errorf("%+v %v", settings, err)
	}
	run.Applied.Resolve("workflow.pipeline", "vendas", "new")
	if back, _ = known.installed(t.Context(), run, written, func(int, string) string { return "id" }); back[0].Settings.value.(map[string]any)["pipeline_id"] != "new" {
		t.Error("the applied pipeline was not preferred")
	}
}

func TestBoardPagesAreChecked(t *testing.T) {
	request := &boardRequest{Period: Period{Preset: period.Custom}, Pages: []Page{
		{ID: "p", Title: strings.Repeat("t", 81), Widgets: []Widget{placed("a", "gone", nil)}}, {ID: "p", Widgets: []Widget{placed("a", sample.Key, nil)}},
	}, Devices: []string{team, team, "x"}}
	var problems fault.Problems
	request.pages(arranging(), &problems)
	devices := request.devices(&problems)
	expected := []string{
		"pages.0.title", "pages.0.widgets.0.key", "pages.0.period.from", "pages.0.period.to", "pages.1.id", "pages.1.widgets", "pages.1.period.from", "pages.1.period.to", "devices.2",
	}
	if found := fieldsOf(problems); !slices.Equal(found, expected) || len(devices) != 1 {
		t.Errorf("%v %v", found, devices)
	}
}

func TestDevicesSeeOnlySafeWidgets(t *testing.T) {
	board := &Board{Pages: []Page{{ID: "p", Widgets: []Widget{placed("a", "safe", nil), placed("b", sample.Key, nil), placed("c", "gone", nil)}}}, Devices: []string{"tv"}}
	seen := catalog{sample, {Key: "safe", DisplaySafe: true}}
	device := board.shownTo(&access.Scope{Token: &access.Token{ID: "tv"}}, seen)
	if person := board.shownTo(&access.Scope{}, seen); len(person.Pages[0].Widgets) != 2 || len(person.Devices) != 1 {
		t.Errorf("%+v", person)
	}
	if len(device.Pages[0].Widgets) != 1 || len(device.Devices) != 0 || len(board.Pages[0].Widgets) != 3 {
		t.Errorf("%+v", device)
	}
}

func TestPackagePagesAreChecked(t *testing.T) {
	known, issues := &references{catalog{sample}, nil}, portable.Issues{}
	known.checkPages([]packagePage{{Title: strings.Repeat("t", 81), Widgets: append(make([]packageWidget, 12), packageWidget{Key: sample.Key, Size: "small"})}}, "0.pages", &issues)
	if len(issues) != 2+24 || issues[0].Code != "too_long" || issues[1].Code != "too_many_widgets" || issues[2].Path != "0.pages.0.widgets.0.key" {
		t.Errorf("%+v", issues)
	}
}
