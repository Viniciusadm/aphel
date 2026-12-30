package workflow

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/record"
)

const (
	Key        = "workflow"
	Pipelines  = "workflow.pipeline"
	Stages     = "workflow.stage"
	LostReason = "workflow.lost_reason"
	Staged     = "workflow.staged"

	CodePipelineNotFound = "pipeline_not_found"

	DaysInStageField = "days_in_stage"
	IsRottingField   = "is_rotting"
	RottingAtField   = "rotting_at"
	EnteredColumn    = "stage_entered_at"
)

var Contract = module.Contract{Name: "workflow", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: Staged, Kind: module.ExtensionPointKey, Description: "Entity stage, pipeline and completion field mappings"},
	{Key: Stages, Kind: module.ReferenceKey, Description: "A workflow stage"},
}}

type Kind string

const (
	Open     Kind = "open"
	Done     Kind = "done"
	Canceled Kind = "canceled"
)

func (Kind) Choices() []string { return []string{"open", "done", "canceled"} }

func (k Kind) Known() bool { return slices.Contains(k.Choices(), string(k)) }

type DefaultStage struct {
	Name        field.Labels `json:"name"`
	Kind        Kind         `json:"kind"`
	Probability int          `json:"probability"`
}

type Mapping struct {
	Rotting          bool                  `json:"rotting"`
	StageField       string                `json:"stage_field"`
	PipelineField    string                `json:"pipeline_field"`
	EnteredAtField   string                `json:"entered_at_field"`
	StateField       *string               `json:"state_field"`
	ActiveState      *string               `json:"active_state"`
	CompletedStates  []string              `json:"completed_states"`
	RequiredKinds    []Kind                `json:"required_kinds"`
	KindLabels       map[Kind]field.Labels `json:"kind_labels"`
	Probability      bool                  `json:"probability"`
	LostReasons      bool                  `json:"lost_reasons"`
	CompletionByTeam bool                  `json:"completion_by_team"`
	DefaultStages    []DefaultStage        `json:"default_stages"`
}

func Stage(change func(*Mapping)) record.Traits {
	mapping := Mapping{
		StageField: "stage_id", PipelineField: "pipeline_id", EnteredAtField: "stage_entered_at", CompletedStates: []string{},
		RequiredKinds: []Kind{Open, Done}, KindLabels: map[Kind]field.Labels{}, DefaultStages: []DefaultStage{},
	}
	if change != nil {
		change(&mapping)
	}
	return record.Traits{Staged: mapping}
}

func MappingOf(entity *record.Entity) (Mapping, bool) {
	if entity == nil || !entity.Has(Staged) {
		return Mapping{}, false
	}
	usual := Stage(nil)[Staged].(Mapping)
	switch written := entity.Traits[Staged].(type) {
	case nil, bool:
		return usual, true
	case Mapping:
		return written, true
	default:
		content, err := json.Marshal(written)
		if err == nil {
			err = json.Unmarshal(content, &usual)
		}
		return usual, err == nil
	}
}

func (m *Mapping) Requires(kind Kind) bool { return slices.Contains(m.RequiredKinds, kind) }

type Pipeline struct {
	ID         string       `json:"id" db:"id,key"`
	RecordType string       `json:"record_type" db:"record_type,fixed"`
	Name       string       `json:"name" db:"name,audit"`
	IsDefault  bool         `json:"is_default" db:"is_default,fixed"`
	Position   int          `json:"position" db:"position,fixed"`
	Active     bool         `json:"is_active" db:"is_active,audit"`
	TeamIDs    []string     `json:"team_ids" db:"team_ids,audit" read:"(SELECT COALESCE(JSON_ARRAYAGG(pt.team_id), JSON_ARRAY()) FROM workflow_teams pt WHERE pt.pipeline_id = workflow.id)"`
	CreatedAt  clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt  clock.Moment `json:"updated_at" db:"updated_at"`
}

func (p *Pipeline) Restricted() bool { return len(p.TeamIDs) > 0 }

func (p *Pipeline) VisibleTo(scope *access.Scope) bool {
	return !p.Restricted() || SeesEveryPipeline(scope) || slices.ContainsFunc(scope.TeamIDs, func(id string) bool { return slices.Contains(p.TeamIDs, id) })
}

func (p *Pipeline) Ref() Ref { return Ref{p.ID, p.Name} }

func SeesEveryPipeline(scope *access.Scope) bool { return scope.Has(access.SettingsManage) }

func Restriction(scope *access.Scope, pipelines []Pipeline) (visible []string, restricted bool) {
	if SeesEveryPipeline(scope) || !slices.ContainsFunc(pipelines, func(known Pipeline) bool { return known.Restricted() }) {
		return nil, false
	}
	for index := range pipelines {
		if pipelines[index].VisibleTo(scope) {
			visible = append(visible, pipelines[index].ID)
		}
	}
	return visible, true
}

type PipelineStage struct {
	ID            string       `json:"id" db:"id,key"`
	PipelineID    string       `json:"pipeline_id" db:"pipeline_id,fixed"`
	Name          string       `json:"name" db:"name,audit"`
	Position      int          `json:"position" db:"position,fixed"`
	Probability   int          `json:"probability" db:"probability,audit"`
	RottingDays   *int         `json:"rotting_days" db:"rotting_days,audit"`
	Kind          Kind         `json:"kind" db:"kind,audit"`
	Active        bool         `json:"is_active" db:"is_active,audit"`
	EntryRequired []string     `json:"entry_required_fields" db:"entry_required_fields,audit,sparse"`
	ExitRequired  []string     `json:"exit_required_fields" db:"exit_required_fields,audit,sparse"`
	CreatedAt     clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt     clock.Moment `json:"updated_at" db:"updated_at"`
}

func (s *PipelineStage) Ref() Ref { return Ref{s.ID, s.Name} }

func FirstActive(stages []PipelineStage, kind Kind) *PipelineStage {
	var first *PipelineStage
	for index := range stages {
		stage := &stages[index]
		if stage.Active && stage.Kind == kind && (first == nil || cmp.Or(cmp.Compare(stage.Position, first.Position), cmp.Compare(stage.ID, first.ID)) < 0) {
			first = stage
		}
	}
	return first
}

type Reason struct {
	ID        string       `json:"id" db:"id,key"`
	Name      string       `json:"name" db:"name,audit"`
	Position  int          `json:"position" db:"position,fixed"`
	Active    bool         `json:"is_active" db:"is_active,audit"`
	CreatedAt clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt clock.Moment `json:"updated_at" db:"updated_at"`
}

type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Catalog interface {
	Pipelines(ctx context.Context, recordType string) ([]Pipeline, error)
	Pipeline(ctx context.Context, id string) (*Pipeline, error)
	DefaultPipeline(ctx context.Context, recordType string) (*Pipeline, error)
	Stages(ctx context.Context, pipelineIDs ...string) ([]PipelineStage, error)
	Stage(ctx context.Context, id string) (*PipelineStage, error)
	StageNames(ctx context.Context, ids []string) (map[string]string, error)
	LostReasons(ctx context.Context) ([]Reason, error)
	LostReason(ctx context.Context, id string) (*Reason, error)
	Views(ctx context.Context, recordType string) ([]PipelineView, error)
}

func CatalogOf(ctx context.Context) (Catalog, error) {
	return module.Require[Catalog](ctx, "workflow_unavailable", "workflow is unavailable")
}

type PipelineView struct {
	Pipeline
	Stages []StageView `json:"stages"`
}

type StageView struct {
	PipelineStage
	Records int `json:"record_count"`
}

func PipelineMissing() error {
	return fault.New(fault.NotFound, CodePipelineNotFound, "pipeline was not found")
}

type Usage struct {
	Total  int
	Active int
}

type Location struct {
	PipelineID string
	StageID    string
}

type Movement struct {
	From, To       Ref
	TargetPipeline string
	Pipelines      *[2]Ref
}

type Source interface {
	RecordType() string
	Counts(ctx context.Context, stages []PipelineStage) (map[string]int, error)
	Usage(ctx context.Context, pipelineID string, stageIDs []string) (map[string]Usage, error)
	Location(ctx context.Context, id string) (*Location, error)
	Move(ctx context.Context, tx *database.Tx, movement Movement) (int, error)
}

func Sources(ctx context.Context) ([]Source, error) { return module.Extensions[Source](ctx) }

func EverySource(ctx context.Context) ([]Source, error) { return module.AllExtensions[Source](ctx) }

func LocationOf(ctx context.Context, recordType, id string) (*Location, error) {
	sources, err := Sources(ctx)
	if err != nil {
		return nil, err
	}
	if known := slices.IndexFunc(sources, func(source Source) bool { return source.RecordType() == recordType }); known >= 0 {
		return sources[known].Location(ctx, id)
	}
	return FindLocation(ctx, sources, id)
}

func FindLocation(ctx context.Context, sources []Source, id string) (*Location, error) {
	for _, source := range sources {
		if found, err := source.Location(ctx, id); err != nil || found != nil {
			return found, err
		}
	}
	return nil, nil
}
