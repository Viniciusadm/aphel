package scoring

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
	"aphel/tenant"
)

const (
	invalidModel = "invalid scoring model"
	modelKind    = "scoring.scoring_model"
	modelEvent   = "scoring_model."
	unsupported  = "does not support scoring models"
	bandsMessage = "must be greater than warm_from"
	nameMessage  = "must have between 1 and 120 characters"
)

type criterionRequest struct {
	Key       *string `json:"key"`
	Label     string  `json:"label"`
	Kind      Kind    `json:"kind"`
	Filter    any     `json:"filter,default"`
	Signal    *Signal `json:"signal"`
	Points    int64   `json:"points"`
	MaxPoints *int64  `json:"max_points"`
	DecayDays *int64  `json:"decay_days"`
}

type createRequest struct {
	RecordType  string             `json:"record_type"`
	Key         *string            `json:"key"`
	Name        string             `json:"name"`
	Description *string            `json:"description"`
	Primary     *bool              `json:"is_primary"`
	Active      *bool              `json:"is_active"`
	Warm        *int64             `json:"warm_from"`
	Hot         *int64             `json:"hot_from"`
	Criteria    []criterionRequest `json:"criteria,default"`
}

type updateRequest struct {
	Name        *string                  `json:"name"`
	Description payload.Optional[string] `json:"description"`
	Primary     *bool                    `json:"is_primary"`
	Active      *bool                    `json:"is_active"`
	Warm        *int64                   `json:"warm_from"`
	Hot         *int64                   `json:"hot_from"`
	Criteria    *[]criterionRequest      `json:"criteria"`
}

func draftsOf(requests []criterionRequest) []draft {
	drafts := make([]draft, len(requests))
	for index, r := range requests {
		drafts[index] = draft{r.Key, r.Label, string(r.Kind), r.Filter, (*string)(r.Signal), r.Points, r.MaxPoints, r.DecayDays}
	}
	return drafts
}

func missingModel() error {
	return fault.New(fault.NotFound, "scoring_model_not_found", "scoring model was not found")
}

func threshold(written *int64, field string, usual int32, problems *fault.Problems) int32 {
	if written == nil {
		return usual
	}
	if *written < -highestThreshold || *written > highestThreshold {
		problems.Check(field, fmt.Sprintf("must be between -%d and %d", highestThreshold, highestThreshold))
		return usual
	}
	return int32(*written)
}

func scored(ctx context.Context) (func(kind string) bool, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return func(kind string) bool {
		entity := registry.Find(kind)
		return entity != nil && entity.Has(subjectTrait)
	}, nil
}

func listModels(ctx context.Context, kind string) ([]Model, error) {
	if err := access.Require(ctx, crm.ManageScoring); err != nil {
		return nil, err
	}
	find := everyModel
	if kind != "" {
		find = func(ctx context.Context) ([]Model, error) { return modelsOf(ctx, kind) }
	}
	found, err := find(ctx)
	return append([]Model{}, found...), err
}

func getModel(ctx context.Context, written string) (*Model, error) {
	if err := access.Require(ctx, crm.ManageScoring); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missingModel()
	}
	model, err := modelByID(ctx, id)
	if err == nil && model == nil {
		err = missingModel()
	}
	return model, err
}

func (r *createRequest) model(ctx context.Context, entity *record.Entity, problems *fault.Problems) (*Model, error) {
	subject, err := scored(ctx)
	if err != nil {
		return nil, err
	}
	if !subject(entity.Type) {
		problems.Check("record_type", unsupported)
	}
	existing, err := outlines(ctx)
	if err != nil {
		return nil, err
	}
	if len(existing) >= mostModels {
		problems.Check("record_type", fmt.Sprintf("the organization can have at most %d scoring models", mostModels))
	}
	taken := func(key string) bool {
		return slices.ContainsFunc(existing, func(known Model) bool { return known.Key == key })
	}
	model := &Model{ID: clock.NewID(), RecordType: entity.Type, Name: strings.TrimSpace(r.Name), Description: tidy(r.Description), Active: r.Active == nil || *r.Active}
	if key := tidy(r.Key); key != nil {
		model.Key = *key
	} else {
		model.Key = configuration.FreeKey(r.Name, longestBase, taken)
	}
	if !configuration.ValidKey(model.Key) {
		problems.Check("key", configuration.KeyShape)
	} else if taken(model.Key) {
		problems.Check("key", "is already used by another scoring model")
	}
	model.Warm = threshold(r.Warm, "warm_from", usualWarm, problems)
	model.Hot = threshold(r.Hot, "hot_from", usualHot, problems)
	model.Criteria = append([]Criterion{}, buildCriteria(draftsOf(r.Criteria), nil, problems)...)
	if r.Primary != nil {
		model.Primary = *r.Primary
	} else {
		model.Primary = !slices.ContainsFunc(existing, func(known Model) bool { return known.RecordType == model.RecordType && known.Primary })
	}
	return model, nil
}

func (m *Model) check(ctx context.Context, entity *record.Entity, written []Criterion, problems *fault.Problems) error {
	if length := utf8.RuneCountInString(m.Name); length == 0 || length > longestName {
		problems.Check("name", nameMessage)
	}
	if m.Description != nil && utf8.RuneCountInString(*m.Description) > longestDescription {
		problems.Check("description", fmt.Sprintf("must have at most %d characters", longestDescription))
	}
	if m.Warm >= m.Hot {
		problems.Check("hot_from", bandsMessage)
	}
	if err := checkFilters(ctx, entity, written, problems); err != nil {
		return err
	}
	return problems.Failure(invalidModel)
}

func createModel(ctx context.Context, request createRequest) (*Model, error) {
	if err := access.Require(ctx, crm.ManageScoring); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(strings.TrimSpace(request.RecordType))
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	model, err := request.model(ctx, entity, &problems)
	if err != nil {
		return nil, err
	}
	if err := model.check(ctx, entity, model.Criteria, &problems); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	model.CreatedBy, model.UpdatedBy = &scope.UserID, &scope.UserID
	models.Touch(model, clock.Now(), true)
	return model, save(ctx, "created", nil, model, model.Active, insertModel)
}

func (r *updateRequest) apply(current *Model, problems *fault.Problems) (next *Model, written []Criterion) {
	next = new(*current)
	if r.Name != nil {
		next.Name = strings.TrimSpace(*r.Name)
	}
	if r.Description.Set {
		next.Description = tidy(r.Description.Value)
	}
	if r.Primary != nil {
		next.Primary = *r.Primary
	}
	if r.Active != nil {
		next.Active = *r.Active
	}
	next.Warm = threshold(r.Warm, "warm_from", current.Warm, problems)
	next.Hot = threshold(r.Hot, "hot_from", current.Hot, problems)
	if r.Criteria != nil {
		written = buildCriteria(draftsOf(*r.Criteria), current.Criteria, problems)
		next.Criteria = append([]Criterion{}, written...)
	}
	return next, written
}

func (m *Model) rescores(before *Model) bool {
	return m.Active != before.Active || m.bands() != before.bands() || !reflect.DeepEqual(snapshots(m.Criteria), snapshots(before.Criteria))
}

func updateModelBy(ctx context.Context, id string, expected *time.Time, request updateRequest) (*Model, error) {
	current, err := getModel(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(current.RecordType)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	next, written := request.apply(current, &problems)
	if err := next.check(ctx, entity, written, &problems); err != nil {
		return nil, err
	}
	if reflect.DeepEqual(current.snapshot(), next.snapshot()) {
		return current, nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	next.UpdatedBy = &scope.UserID
	models.Touch(next, clock.Now(), false)
	return next, save(ctx, "updated", current, next, next.Active && next.rescores(current), updateModel)
}

func deleteModel(ctx context.Context, id string) error {
	model, err := getModel(ctx, id)
	if err != nil {
		return err
	}
	return save(ctx, "deleted", model, nil, false, func(ctx context.Context, tx *database.Tx, _ *Model) error { return models.Delete(ctx, tx, model) })
}

func recalculateNow(ctx context.Context, id string) error {
	model, err := getModel(ctx, id)
	if err != nil {
		return err
	}
	_, err = jobs.EnqueueNow(ctx, recalculation(model.ID))
	return err
}

func recalculation(model string) jobs.Job {
	return jobs.Job{Kind: recalculateJob, Payload: map[string]any{"model_id": model}}
}

func save(ctx context.Context, verb string, before, after *Model, rescore bool, write func(context.Context, *database.Tx, *Model) error) error {
	var old, updated any
	subject := after
	if before != nil {
		old = before.snapshot()
	}
	if after != nil {
		updated = after.snapshot()
	} else {
		subject = before
	}
	changes, err := change.Between(old, updated)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := write(ctx, tx, after); err != nil {
			return err
		}
		if err := change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: modelKind, ID: subject.ID}, Type: modelEvent + verb, Changes: changes,
			Payload: map[string]any{"changes": append([]change.Field{}, changes...), "model": subject.summary()},
		}); err != nil || !rescore {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, recalculation(subject.ID))
		return err
	})
}
