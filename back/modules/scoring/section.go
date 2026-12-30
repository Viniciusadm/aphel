package scoring

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/payload"
	"aphel/portable"
	"aphel/query"
)

const sectionKey = "scoring_models"

type packageCriterion struct {
	_         payload.Strict
	Key       string  `json:"key"`
	Label     string  `json:"label"`
	Kind      string  `json:"kind"`
	Filter    any     `json:"filter,omitempty,default"`
	Signal    *string `json:"signal,omitempty"`
	Points    int64   `json:"points"`
	MaxPoints *int64  `json:"max_points,omitempty"`
	DecayDays *int64  `json:"decay_days,omitempty"`
}

type packageModel struct {
	_           payload.Strict
	Key         string             `json:"key"`
	RecordType  string             `json:"record_type"`
	Name        string             `json:"name"`
	Description *string            `json:"description,omitempty"`
	Primary     bool               `json:"primary,default"`
	Active      bool               `json:"active,default"`
	Warm        int32              `json:"warm_from,default"`
	Hot         int32              `json:"hot_from,default"`
	Criteria    []packageCriterion `json:"criteria,default"`
}

func (m *packageModel) Defaults() { m.Active, m.Warm, m.Hot = true, usualWarm, usualHot }

func (m *packageModel) drafts() []draft {
	drafts := make([]draft, len(m.Criteria))
	for index, c := range m.Criteria {
		drafts[index] = draft{&c.Key, c.Label, c.Kind, c.Filter, c.Signal, c.Points, c.MaxPoints, c.DecayDays}
	}
	return drafts
}

var section = &portable.Section[[]packageModel]{Name: sectionKey, Place: 220, Read: exported, Check: checkPackage, Steps: steps}

func wide(number *int32) *int64 {
	if number == nil {
		return nil
	}
	return new(int64(*number))
}

func written(filter *query.Filter) any {
	if filter == nil {
		return nil
	}
	return filter
}

func exported(ctx context.Context) (any, error) {
	known, err := everyModel(ctx)
	if err != nil || len(known) == 0 {
		return nil, err
	}
	entries := make([]packageModel, len(known))
	for index, model := range known {
		entry := packageModel{
			Key: model.Key, RecordType: model.RecordType, Name: model.Name, Description: model.Description, Primary: model.Primary, Active: model.Active,
			Warm: model.Warm, Hot: model.Hot, Criteria: make([]packageCriterion, len(model.Criteria)),
		}
		for place, c := range model.Criteria {
			entry.Criteria[place] = packageCriterion{
				Key: c.Key, Label: c.Label, Kind: string(c.Kind), Filter: written(c.Filter), Signal: (*string)(c.Signal), Points: int64(c.Points),
				MaxPoints: wide(c.MaxPoints), DecayDays: wide(c.DecayDays),
			}
		}
		entries[index] = entry
	}
	return entries, nil
}

func checkPackage(ctx context.Context, _ *configuration.Package, content []packageModel, issues *portable.Issues) error {
	subject, err := scored(ctx)
	if err != nil {
		return err
	}
	keys, primaries := map[string]bool{}, map[string]bool{}
	for index := range content {
		model, path := &content[index], strconv.Itoa(index)+"."
		issues.Key(model.Key, path+"key", keys)
		kind := strings.TrimSpace(model.RecordType)
		if !subject(kind) {
			issues.Add(path+"record_type", "invalid_record_type", unsupported)
		}
		if model.Primary && primaries[kind] {
			issues.Add(path+"primary", "duplicated_primary", "only one scoring model can be primary for a record type")
		}
		primaries[kind] = primaries[kind] || model.Primary
		if length := utf8.RuneCountInString(strings.TrimSpace(model.Name)); length == 0 || length > longestName {
			issues.Add(path+"name", "invalid_name", nameMessage)
		}
		if model.Warm >= model.Hot {
			issues.Add(path+"hot_from", "invalid_bands", bandsMessage)
		}
		var problems fault.Problems
		buildCriteria(model.drafts(), nil, &problems)
		for _, problem := range problems {
			issues.Add(path+problem.Field, "invalid_criterion", problem.Message)
		}
	}
	return nil
}

func (m *Model) portable() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "record_type", Value: m.RecordType}, {Name: "name", Value: m.Name}, {Name: "description", Value: m.Description},
		{Name: "is_primary", Value: m.Primary}, {Name: "is_active", Value: m.Active}, {Name: "warm_from", Value: m.Warm}, {Name: "hot_from", Value: m.Hot},
		{Name: "criteria", Value: snapshots(m.Criteria)},
	}
}

func (m *packageModel) merged(current *Model, author string, at time.Time) *Model {
	var (
		model = &Model{ID: clock.NewID(), Key: m.Key, RecordType: strings.TrimSpace(m.RecordType), CreatedBy: &author, CreatedAt: clock.Moment{Time: at}}
		own   []Criterion
	)
	if current != nil {
		model, own = new(*current), current.Criteria
	}
	model.Name, model.Description, model.Primary, model.Active, model.Warm, model.Hot = strings.TrimSpace(m.Name), tidy(m.Description), m.Primary, m.Active, m.Warm, m.Hot
	model.UpdatedBy, model.UpdatedAt = &author, clock.Moment{Time: at}
	criteria := append([]Criterion{}, buildCriteria(m.drafts(), own, new(fault.Problems))...)
	for _, kept := range own {
		if !slices.ContainsFunc(criteria, func(sent Criterion) bool { return sent.Key == kept.Key }) {
			criteria = append(criteria, kept)
		}
	}
	if current != nil {
		for position := range criteria {
			criteria[position].Position = position
		}
	}
	model.Criteria = criteria
	return model
}

func steps(ctx context.Context, _ *configuration.Package, content []packageModel, at time.Time) ([]portable.Step, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := everyModel(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]*Model, len(existing))
	for index := range existing {
		byKey[existing[index].Key] = &existing[index]
	}
	planned := make([]portable.Step, len(content))
	for index := range content {
		entry := &content[index]
		current := byKey[entry.Key]
		model := entry.merged(current, scope.UserID, at)
		item := configuration.NewItem(sectionKey, "scoring_model", entry.Key, model.Name)
		step := portable.Step{Resolves: "scoring.model", ID: model.ID, Write: installing(model, insertModel)}
		if current == nil {
			step.Item = item.Created(model.portable().New())
		} else if changes := configuration.Diff(current.portable(), model.portable()); current.RecordType != strings.TrimSpace(entry.RecordType) {
			step.Item = item.Conflicting(changes, "record_type_mismatch", fmt.Sprintf("the scoring model %s already exists for the record type %s", current.Key, current.RecordType), false)
		} else {
			step.Item, step.Write = item.Compared(changes), installing(model, updateModel)
		}
		planned[index] = step
	}
	return planned, nil
}

func installing(model *Model, write func(context.Context, *database.Tx, *Model) error) func(context.Context, *database.Tx, *configuration.Run) error {
	return func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		if err := write(ctx, tx, model); err != nil || !model.Active {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, recalculation(model.ID))
		return err
	}
}
