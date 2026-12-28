package reports

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/contracts/dashboard"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/period"
	"aphel/query"
)

const (
	chosenReport = "report_id"
	usesPeriod   = "use_dashboard_period"
)

type shownPeriod struct {
	Preset string `json:"preset"`
	From   string `json:"from"`
	To     string `json:"to"`
}

type widgetData struct {
	ReportID   *string           `json:"report_id"`
	UsesPeriod bool              `json:"use_dashboard_period"`
	Period     shownPeriod       `json:"period"`
	Status     string            `json:"status"`
	Report     *Report           `json:"report"`
	Result     *query.Aggregated `json:"result"`
}

var savedReport = &dashboard.Widget{
	Key:        "saved_report",
	Title:      "Relatório salvo",
	Category:   "reports",
	Size:       dashboard.Large,
	Defaults:   map[string]any{chosenReport: nil, usesPeriod: true},
	References: []dashboard.ReferenceSetting{{Field: chosenReport, Kind: reportType}},
	Available:  readsAnything,
	Normalize: func(settings *dashboard.Settings) {
		settings.Set(chosenReport, nil)
		settings.UUID(chosenReport)
		settings.Boolean(usesPeriod, true)
	},
	Data: func(ctx context.Context, view *dashboard.View, settings map[string]any) (any, error) {
		within := dashboard.ShowPeriod(&view.Period)
		shown := &widgetData{UsesPeriod: settings[usesPeriod].(bool), Period: shownPeriod{within.Preset, within.From, within.To}, Status: "no_report"}
		id, chosen := settings[chosenReport].(string)
		if !chosen {
			return shown, nil
		}
		shown.ReportID = &id
		err := shown.fill(ctx, &view.Period)
		return shown, err
	},
}

func readsAnything(ctx context.Context, scope *access.Scope) (bool, error) {
	if scope.Everything() {
		return true, nil
	}
	app, err := module.From(ctx)
	if err != nil {
		return false, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return false, err
	}
	for _, grant := range scope.Grants(nil) {
		if kind, reading := strings.CutSuffix(string(grant.Permission), ".read"); reading && app.Custom(kind) {
			return true, nil
		}
	}
	for _, entity := range registry.All() {
		if scope.Has(entity.Read) {
			return true, nil
		}
	}
	return false, nil
}

func (d *widgetData) fill(ctx context.Context, within *period.Period) error {
	by := &overrides{}
	if d.UsesPeriod {
		by.Preset = new(string(within.Preset))
		if within.Preset == period.Custom {
			by.From, by.To = new(within.From.Format(period.DayLayout)), new(within.To.Format(period.DayLayout))
		}
	}
	report, result, err := run(ctx, *d.ReportID, by)
	if fault.Is(err, codePeriodRequired) {
		report, result, err = run(ctx, *d.ReportID, &overrides{})
	}
	switch {
	case err == nil:
		d.Status, d.Report, d.Result = "ok", report, result
	case fault.Forbids(err), fault.Is(err, fields.CodeNotAccessible), fault.From(err).Kind == fault.NotFound:
		d.Status = "unavailable"
	default:
		return err
	}
	return nil
}
