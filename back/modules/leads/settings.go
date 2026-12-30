package leads

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/people"
	"aphel/crud"
	"aphel/database"
	"aphel/fields"
)

const settingsUpdated = "lifecycle.settings_updated"

type stageView struct {
	Value    string  `json:"value"`
	Label    string  `json:"label"`
	Color    *string `json:"color"`
	Position int     `json:"position"`
	Active   bool    `json:"is_active"`
}

type settingsView struct {
	Configured   bool          `json:"configured"`
	Rules        []Rule        `json:"rules"`
	Disqualified *string       `json:"disqualified_stage"`
	Stages       []stageView   `json:"stages"`
	UpdatedAt    *clock.Moment `json:"updated_at"`
}

func optionsOf(ctx context.Context, kind string) (stageOptions, error) {
	known, err := fields.Definitions(ctx, kind)
	if err != nil {
		return nil, err
	}
	for index := range known {
		if known[index].Key == stageField {
			return known[index].Options, nil
		}
	}
	return nil, nil
}

func (s *Settings) view(options stageOptions) *settingsView {
	view := &settingsView{s.UpdatedAt != nil, s.Rules, s.Disqualified, make([]stageView, len(options)), s.UpdatedAt}
	for index, option := range options {
		view.Stages[index] = stageView{option.Value, option.Label, option.Color, option.Position, option.Active}
	}
	return view
}

func currentSettings(ctx context.Context) (*Settings, stageOptions, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, nil, err
	}
	current, err := readSettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	options, err := optionsOf(ctx, people.Record)
	return current, options, err
}

func showSettings(ctx context.Context) (*settingsView, error) {
	current, options, err := currentSettings(ctx)
	if err != nil {
		return nil, err
	}
	return current.view(options), nil
}

func saveSettings(ctx context.Context, expected *time.Time, request *settingsRequest) (*settingsView, error) {
	current, options, err := currentSettings(ctx)
	if err != nil {
		return nil, err
	}
	if current.UpdatedAt != nil {
		if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
			return nil, err
		}
	}
	next, err := request.over(current, options)
	if err != nil {
		return nil, err
	}
	changes, err := change.Between(current.snapshot(), next.snapshot())
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 && current.UpdatedAt != nil {
		return current.view(options), nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	next.UpdatedAt = &clock.Moment{Time: clock.Now()}
	return next.view(options), transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := writeSettings(ctx, tx, next, scope.UserID, next.UpdatedAt.Time); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Type: settingsUpdated, Payload: next.snapshot(), Changes: changes})
	})
}
