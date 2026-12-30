package goals

import (
	"context"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/period"
)

type widgetData struct {
	ActiveOn clock.Day `json:"active_on"`
	Limit    int64     `json:"limit"`
	OnlyMine bool      `json:"only_mine"`
	UserID   string    `json:"user_id"`
	Total    int       `json:"total"`
	Items    []View    `json:"items"`
}

var progressWidget = &dashboard.Widget{
	Key:           "goals_progress",
	Title:         "Metas",
	Category:      "sales",
	Size:          dashboard.Medium,
	IgnoresPeriod: true,
	Defaults:      map[string]any{"limit": 5, "only_mine": false},
	Normalize: func(settings *dashboard.Settings) {
		settings.Integer("limit", 5, 1, 20)
		settings.Boolean("only_mine", false)
	},
	Data: func(ctx context.Context, view *dashboard.View, settings map[string]any) (any, error) {
		scope, err := access.From(ctx)
		if err != nil {
			return nil, err
		}
		shown := &widgetData{Limit: settings["limit"].(int64), OnlyMine: settings["only_mine"].(bool), UserID: scope.UserID}
		wanted := &listing{Current: new(true)}
		if shown.OnlyMine {
			wanted.OwnerType, wanted.UserID = new(ofUser), &scope.UserID
		}
		if shown.Items, shown.Total, err = list(ctx, wanted, 0, int(shown.Limit)); err != nil {
			return nil, err
		}
		shown.ActiveOn = clock.Day{Time: period.LocalDay(view.Now, view.Zone)}
		return shown, nil
	},
}
