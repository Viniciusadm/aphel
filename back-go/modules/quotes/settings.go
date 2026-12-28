package quotes

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/workflow"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/payload"
	"aphel/records"
)

const longestValidity = 3_650

type settings struct {
	ValidDays *uint16           `json:"default_valid_days"`
	Terms     *string           `json:"default_terms"`
	Stages    map[string]string `json:"accept_stages"`
	UpdatedAt *clock.Moment     `json:"updated_at"`
}

type settingsRequest struct {
	ValidDays payload.Optional[uint16] `json:"default_valid_days"`
	Terms     payload.Optional[string] `json:"default_terms"`
	Stages    *map[string]*string      `json:"accept_stages"`
}

func (s *settings) expiry(from clock.Day) *clock.Day {
	if s.ValidDays == nil {
		return nil
	}
	return &clock.Day{Time: from.AddDate(0, 0, int(*s.ValidDays))}
}

func (s *settings) snapshot() map[string]any {
	return map[string]any{"default_valid_days": s.ValidDays, "default_terms": s.Terms, "accept_stages": s.Stages}
}

func getSettings(ctx context.Context) (*settings, error) {
	if err := access.RequireAny(ctx, access.SettingsManage, crm.ReadQuotes); err != nil {
		return nil, access.Require(ctx, crm.ReadQuotes)
	}
	return readSettings(ctx)
}

func updateSettings(ctx context.Context, expected *time.Time, request *settingsRequest) (*settings, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	current, err := readSettings(ctx)
	if err != nil {
		return nil, err
	}
	if current.UpdatedAt != nil {
		if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
			return nil, err
		}
	}
	next, err := current.with(ctx, request)
	if err != nil {
		return nil, err
	}
	changes, err := change.Between(current.snapshot(), next.snapshot())
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 && current.UpdatedAt != nil {
		return current, nil
	}
	next.UpdatedAt = &clock.Moment{Time: clock.Now()}
	return next, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := next.save(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: "quotes.quote_settings", ID: uuid.Nil.String()}, Type: "quote_settings.updated", Payload: records.ChangesPayload(changes), Changes: changes,
		})
	})
}

func (s *settings) with(ctx context.Context, request *settingsRequest) (*settings, error) {
	next, problems := *s, fault.Problems{}
	if request.ValidDays.Set {
		if days := request.ValidDays.Value; days != nil && (*days == 0 || *days > longestValidity) {
			problems.Check("default_valid_days", fmt.Sprintf("must be between 1 and %d", longestValidity))
		} else {
			next.ValidDays = days
		}
	}
	if request.Terms.Set {
		next.Terms = bounded(&problems, "default_terms", request.Terms.Value, longestText)
	}
	if request.Stages != nil {
		var err error
		if next.Stages, err = chosenStages(ctx, *request.Stages, &problems); err != nil {
			return nil, err
		}
	}
	fields.SortProblems(problems)
	return &next, problems.Failure("invalid quote settings")
}

func chosenStages(ctx context.Context, written map[string]*string, problems *fault.Problems) (map[string]string, error) {
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, err
	}
	stages := map[string]string{}
	for _, pipeline := range slices.Sorted(maps.Keys(written)) {
		path := "accept_stages." + pipeline
		id, valid := clock.ParseID(pipeline)
		if !valid {
			problems.Check(path, "must be keyed by a pipeline id")
			continue
		}
		asked := chosen(written[pipeline])
		if asked == "" {
			continue
		}
		var stage *workflow.PipelineStage
		if known, valid := clock.ParseID(asked); valid {
			if stage, err = catalog.Stage(ctx, known); err != nil {
				return nil, err
			}
		}
		if stage == nil || stage.PipelineID != id || stage.Kind != workflow.Open {
			problems.Check(path, "must be an open stage of that pipeline")
			continue
		}
		stages[id] = stage.ID
	}
	return stages, nil
}
