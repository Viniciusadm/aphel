package renewals

import (
	"cmp"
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
	"aphel/contracts/deals"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/payload"
	"aphel/portable"
)

const (
	sectionKey = "pipeline_renewals"
	itemKind   = "pipeline_renewal"
)

type packageRenewal struct {
	_              payload.Strict
	Pipeline       string `json:"pipeline"`
	Enabled        bool   `json:"enabled,default"`
	DaysBefore     uint16 `json:"days_before,default"`
	TargetPipeline string `json:"target_pipeline"`
	TargetStage    string `json:"target_stage"`
	Prefix         string `json:"title_prefix,default"`
	Owner          string `json:"owner,default"`
}

func (p *packageRenewal) Defaults() {
	p.Enabled, p.DaysBefore, p.Prefix, p.Owner = true, usualDays, usualPrefix, string(originalOwner)
}

func (p *packageRenewal) snapshot() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "enabled", Value: p.Enabled}, {Name: "days_before", Value: p.DaysBefore}, {Name: "target_pipeline", Value: p.TargetPipeline},
		{Name: "target_stage", Value: p.TargetStage}, {Name: "title_prefix", Value: p.Prefix}, {Name: "owner", Value: p.Owner},
	}
}

var section = &portable.Section[[]packageRenewal]{Name: sectionKey, Place: 80, Read: exported, Check: check, Steps: steps}

type surroundings struct {
	*configuration.Index
	names  map[string]string
	keys   map[string]string
	stages map[string]*workflow.PipelineStage
}

func surround(ctx context.Context) (*surroundings, error) {
	index, err := configuration.LoadIndex(ctx, workflow.Stages)
	if err != nil {
		return nil, err
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, err
	}
	pipelines, err := catalog.Pipelines(ctx, deals.RecordType)
	if err != nil {
		return nil, err
	}
	around, ids := &surroundings{Index: index, names: map[string]string{}, keys: map[string]string{}, stages: map[string]*workflow.PipelineStage{}}, make([]string, len(pipelines))
	for place := range pipelines {
		ids[place], around.names[pipelines[place].ID] = pipelines[place].ID, pipelines[place].Name
	}
	stages, err := catalog.Stages(ctx, ids...)
	for place := range stages {
		stage := &stages[place]
		around.stages[stage.ID] = stage
		around.keys[stage.PipelineID], _, _ = strings.Cut(index.Key(workflow.Stages, stage.ID), "/")
	}
	return around, err
}

func (s *surroundings) pipeline(key string) string {
	for id, known := range s.keys {
		if known == key && s.names[id] != "" {
			return id
		}
	}
	return ""
}

func (s *surroundings) resolved(run *configuration.Run, key string) string {
	return cmp.Or(run.Applied.Resolved(workflow.Pipelines, key), s.pipeline(key))
}

func (s *surroundings) portable(known *settings) *packageRenewal {
	pipeline, target, stage := s.keys[known.PipelineID], s.keys[known.TargetPipelineID], s.stages[known.TargetStageID]
	if s.names[known.PipelineID] == "" || s.names[known.TargetPipelineID] == "" || stage == nil || stage.PipelineID != known.TargetPipelineID {
		return nil
	}
	return &packageRenewal{
		Pipeline: pipeline, Enabled: known.Enabled, DaysBefore: known.DaysBefore, TargetPipeline: target, Prefix: known.Prefix, Owner: string(known.Owner),
		TargetStage: s.Key(workflow.Stages, stage.ID)[len(target)+1:],
	}
}

func exported(ctx context.Context) (any, error) {
	known, err := saved(ctx, "")
	if err != nil || len(known) == 0 {
		return nil, err
	}
	around, err := surround(ctx)
	if err != nil {
		return nil, err
	}
	written := []packageRenewal{}
	for index := range known {
		if one := around.portable(&known[index]); one != nil {
			written = append(written, *one)
		}
	}
	return written, nil
}

func check(ctx context.Context, whole *configuration.Package, content []packageRenewal, issues *portable.Issues) error {
	if len(content) == 0 {
		return nil
	}
	declared, _ := configuration.ParseSection[[]workflow.PackagePipeline](whole.Section(workflow.Section))
	packaged := map[string]*workflow.PackagePipeline{}
	for index := range declared {
		packaged[declared[index].Key] = &declared[index]
	}
	around, err := surround(ctx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for index := range content {
		around.check(&content[index], strconv.Itoa(index)+".", packaged, seen, issues)
	}
	return nil
}

func (s *surroundings) check(entry *packageRenewal, path string, packaged map[string]*workflow.PackagePipeline, seen map[string]bool, issues *portable.Issues) {
	const unknown = "must be the key of a pipeline of the package or of the organization"
	known := func(key string) bool { return packaged[key] != nil || s.pipeline(key) != "" }
	if !known(entry.Pipeline) {
		issues.Add(path+"pipeline", "unknown_pipeline", unknown)
	} else if seen[entry.Pipeline] {
		issues.Add(path+"pipeline", "duplicated_key", "is declared more than once")
	}
	seen[entry.Pipeline] = true
	if !known(entry.TargetPipeline) {
		issues.Add(path+"target_pipeline", "unknown_pipeline", unknown)
	} else if !s.opens(entry, packaged[entry.TargetPipeline]) {
		issues.Add(path+"target_stage", "unknown_stage", "must be the key of an active open stage of the target pipeline")
	}
	if entry.DaysBefore > mostDays {
		issues.Add(path+"days_before", "invalid_days_before", fmt.Sprintf("must be between 0 and %d", mostDays))
	}
	if utf8.RuneCountInString(entry.Prefix) > longestPrefix {
		issues.Add(path+"title_prefix", "invalid_title_prefix", fmt.Sprintf("must have at most %d characters", longestPrefix))
	}
	if !slices.Contains(ownerMode("").Choices(), entry.Owner) {
		issues.Add(path+"owner", "invalid_owner", "must be original or none")
	}
}

func (s *surroundings) opens(entry *packageRenewal, packaged *workflow.PackagePipeline) bool {
	if packaged != nil {
		return slices.ContainsFunc(packaged.Stages, func(stage workflow.PackageStage) bool {
			return stage.Key == entry.TargetStage && stage.Kind == string(workflow.Open)
		})
	}
	stage := s.stages[s.ID(workflow.Stages, workflow.StageKey(entry.TargetPipeline, entry.TargetStage))]
	return stage != nil && stage.Kind == workflow.Open && stage.Active
}

func steps(ctx context.Context, _ *configuration.Package, content []packageRenewal, at time.Time) ([]portable.Step, error) {
	if len(content) == 0 {
		return nil, nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	around, err := surround(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := saved(ctx, "")
	if err != nil {
		return nil, err
	}
	planned := make([]portable.Step, len(content))
	for index := range content {
		entry := &content[index]
		source := around.pipeline(entry.Pipeline)
		label := around.names[source]
		if label == "" {
			label = entry.Pipeline
		}
		item := configuration.NewItem(sectionKey, itemKind, entry.Pipeline, label)
		place := slices.IndexFunc(existing, func(known settings) bool { return known.PipelineID == source })
		if place < 0 {
			item = item.Created(entry.snapshot().New())
		} else {
			var current configuration.Snapshot
			if known := around.portable(&existing[place]); known != nil {
				current = known.snapshot()
			}
			item = item.Compared(configuration.Diff(current, entry.snapshot()))
		}
		planned[index] = portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
			return around.apply(ctx, tx, run, entry, scope.UserID, clock.Moment{Time: at})
		}}
	}
	return planned, nil
}

func (s *surroundings) apply(ctx context.Context, tx *database.Tx, run *configuration.Run, entry *packageRenewal, author string, at clock.Moment) error {
	source, target := s.resolved(run, entry.Pipeline), s.resolved(run, entry.TargetPipeline)
	stage := s.Resolve(run, workflow.Stages, workflow.StageKey(entry.TargetPipeline, entry.TargetStage))
	if source == "" || target == "" || stage == "" {
		return nil
	}
	next := &settings{
		PipelineID: source, Enabled: entry.Enabled, DaysBefore: min(entry.DaysBefore, mostDays), TargetPipelineID: target, TargetStageID: stage, Prefix: entry.Prefix,
		Owner: ownerMode(entry.Owner), UpdatedBy: &author, CreatedAt: at, UpdatedAt: &at,
	}
	return next.save(ctx, tx)
}
