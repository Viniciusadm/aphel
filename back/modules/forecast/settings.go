package forecast

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/portable"
	"aphel/tenant"

	"github.com/google/uuid"
)

const furthest = 18

type Method string

const (
	byStage    Method = "stage_probability"
	byDeal     Method = "deal_probability"
	commitOnly Method = "commit_only"
)

func (Method) Choices() []string {
	return []string{"stage_probability", "deal_probability", "commit_only"}
}

type Settings struct {
	ID         string        `json:"-" db:"id,key"`
	Method     Method        `json:"method" db:"method,audit"`
	Categories bool          `json:"categories_enabled" db:"categories_enabled,audit"`
	BestCase   int           `json:"best_case_min_probability" db:"best_case_min_probability,audit"`
	Commit     int           `json:"commit_min_probability" db:"commit_min_probability,audit"`
	Horizon    int           `json:"horizon_months" db:"horizon_months,audit"`
	UpdatedAt  *clock.Moment `json:"updated_at" db:"updated_at"`
}

func (s *Settings) snapshot() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "best_case_min_probability", Value: s.BestCase}, {Name: "categories_enabled", Value: s.Categories},
		{Name: "commit_min_probability", Value: s.Commit}, {Name: "horizon_months", Value: s.Horizon}, {Name: "method", Value: s.Method},
	}
}

func (s *Settings) content() map[string]any {
	shown := map[string]any{}
	for _, property := range s.snapshot() {
		shown[property.Name] = property.Value
	}
	return shown
}

func settingsOf(ctx context.Context) (*Settings, error) {
	saved, err := savedSettings(ctx)
	if err != nil || saved != nil {
		return saved, err
	}
	return &Settings{Method: byDeal, BestCase: 50, Commit: 90, Horizon: 6}, nil
}

type settingsRequest struct {
	_          payload.Strict
	Method     *Method `json:"method"`
	Categories *bool   `json:"categories_enabled"`
	BestCase   *int64  `json:"best_case_min_probability"`
	Commit     *int64  `json:"commit_min_probability"`
	Horizon    *int64  `json:"horizon_months"`
}

func within(written *int64, current *int, most int64, field string, problems *fault.Problems) {
	switch {
	case written == nil:
	case *written < 1 || *written > most:
		problems.Check(field, fmt.Sprintf("must be between 1 and %d", most))
	default:
		*current = int(*written)
	}
}

func (s *Settings) merged(request *settingsRequest) (*Settings, fault.Problems) {
	var problems fault.Problems
	next := *s
	if request.Method != nil {
		next.Method = Method(strings.TrimSpace(string(*request.Method)))
		if !slices.Contains(next.Method.Choices(), string(next.Method)) {
			problems.Check("method", "must be stage_probability, deal_probability or commit_only")
		}
	}
	if request.Categories != nil {
		next.Categories = *request.Categories
	}
	within(request.BestCase, &next.BestCase, 100, "best_case_min_probability", &problems)
	within(request.Commit, &next.Commit, 100, "commit_min_probability", &problems)
	if next.BestCase >= next.Commit {
		problems.Check("commit_min_probability", "must be greater than best_case_min_probability")
	}
	within(request.Horizon, &next.Horizon, furthest, "horizon_months", &problems)
	return &next, problems
}

func updateSettings(ctx context.Context, expected *time.Time, request *settingsRequest) (*Settings, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	current, err := settingsOf(ctx)
	if err != nil {
		return nil, err
	}
	if current.UpdatedAt != nil {
		if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
			return nil, err
		}
	}
	next, problems := current.merged(request)
	if err := problems.Failure("invalid forecast settings"); err != nil {
		return nil, err
	}
	if current.same(next) {
		return current, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return next, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return save(ctx, tx, current, next, clock.Now()) })
}

func (s *Settings) same(next *Settings) bool {
	return s.UpdatedAt != nil && len(settings.Changes(s, next)) == 0
}

func save(ctx context.Context, tx *database.Tx, current, next *Settings, at time.Time) error {
	next.UpdatedAt = &clock.Moment{Time: at}
	if err := write(ctx, tx, next); err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: "forecast.forecast_settings", ID: uuid.Nil.String()}, Type: "forecast_settings.updated",
		Payload: next.content(), Changes: settings.Changes(current, next),
	})
}

type sectionContent struct {
	_          payload.Strict
	Method     *string `json:"method"`
	Categories *bool   `json:"categories_enabled"`
	BestCase   *int64  `json:"best_case_min_probability"`
	Commit     *int64  `json:"commit_min_probability"`
	Horizon    *int64  `json:"horizon_months"`
}

func proposed(ctx context.Context, content *sectionContent) (current, next *Settings, problems fault.Problems, err error) {
	if current, err = settingsOf(ctx); err != nil {
		return nil, nil, nil, err
	}
	next, problems = current.merged(&settingsRequest{
		Method: (*Method)(content.Method), Categories: content.Categories, BestCase: content.BestCase, Commit: content.Commit, Horizon: content.Horizon,
	})
	return current, next, problems, nil
}

var section = &portable.Section[sectionContent]{
	Name: "forecast", Place: 225,
	Read: func(ctx context.Context) (any, error) {
		saved, err := savedSettings(ctx)
		if err != nil || saved == nil {
			return nil, err
		}
		return saved.content(), nil
	},
	Check: func(ctx context.Context, _ *configuration.Package, content sectionContent, issues *portable.Issues) error {
		_, _, problems, err := proposed(ctx, &content)
		for _, problem := range problems {
			issues.Add(problem.Field, "invalid_forecast_settings", problem.Message)
		}
		return err
	},
	Steps: func(ctx context.Context, _ *configuration.Package, content sectionContent, at time.Time) ([]portable.Step, error) {
		current, next, problems, err := proposed(ctx, &content)
		if err != nil || len(problems) > 0 {
			return nil, err
		}
		item := configuration.NewItem("forecast", "forecast_settings", "settings", "Previsão de receita").Compared(configuration.Diff(current.snapshot(), next.snapshot()))
		return []portable.Step{{Item: item, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			return save(ctx, tx, current, next, at)
		}}}, nil
	},
}
