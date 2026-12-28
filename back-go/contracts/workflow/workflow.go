package workflow

import (
	"cmp"
	"context"
	"slices"
	"time"

	"aphel/access"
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
	if entity == nil {
		return Mapping{}, false
	}
	written, found := entity.Traits[Staged]
	if mapping, ok := written.(Mapping); ok {
		return mapping, true
	}
	if !found {
		return Mapping{}, false
	}
	return Stage(nil)[Staged].(Mapping), true
}

func (m *Mapping) Requires(kind Kind) bool { return slices.Contains(m.RequiredKinds, kind) }

type Pipeline struct {
	ID         string
	RecordType string
	Name       string
	IsDefault  bool
	Position   int
	Active     bool
	TeamIDs    []string
	CreatedAt  time.Time
	UpdatedAt  time.Time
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
	ID            string
	PipelineID    string
	Name          string
	Position      int
	Probability   int
	RottingDays   *int
	Kind          Kind
	Active        bool
	EntryRequired []string
	ExitRequired  []string
	CreatedAt     time.Time
	UpdatedAt     time.Time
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
	ID        string
	Name      string
	Position  int
	Active    bool
	CreatedAt time.Time
	UpdatedAt time.Time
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
	Stages []StageView
}

type StageView struct {
	PipelineStage
	Records int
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
	Counts(ctx context.Context, pipelineID string) (map[string]int, error)
	StageUsage(ctx context.Context, stageID string) (Usage, error)
	PipelineUsage(ctx context.Context, pipelineID string) (Usage, error)
	Location(ctx context.Context, id string) (*Location, error)
	Move(ctx context.Context, tx *database.Tx, movement Movement) (int, error)
}

type SourceProvider func(ctx context.Context) ([]Source, error)

func Sources(ctx context.Context) ([]Source, error) {
	declared, err := module.Extensions[Source](ctx)
	if err != nil {
		return nil, err
	}
	providers, err := module.Extensions[SourceProvider](ctx)
	if err != nil {
		return nil, err
	}
	for _, provider := range providers {
		found, err := provider(ctx)
		if err != nil {
			return nil, err
		}
		declared = append(declared, found...)
	}
	return declared, nil
}

func LocationOf(ctx context.Context, recordType, id string) (*Location, error) {
	sources, err := Sources(ctx)
	if err != nil {
		return nil, err
	}
	owns := func(source Source) bool { return source.RecordType() == recordType }
	if known := slices.IndexFunc(sources, owns); known >= 0 {
		return sources[known].Location(ctx, id)
	}
	for _, source := range sources {
		if found, err := source.Location(ctx, id); err != nil || found != nil {
			return found, err
		}
	}
	return nil, nil
}
