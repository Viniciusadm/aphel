package workflow

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	contract "aphel/contracts/workflow"
	"aphel/database"
	"aphel/payload"
	"aphel/portable"
)

const guidanceKey = "stage_guidance"

type packageItem struct {
	_        payload.Strict
	Key      string `json:"key"`
	Label    string `json:"label"`
	Required bool   `json:"required,default"`
}

type packageGuidance struct {
	_        payload.Strict
	Pipeline string        `json:"pipeline"`
	Stage    string        `json:"stage"`
	Guidance string        `json:"guidance,default"`
	Items    []packageItem `json:"items,default"`
}

type writtenGuidance struct {
	texts map[string]*guidanceText
	items map[string][]checklistItem
}

var guidanceSection = &portable.Section[[]packageGuidance]{
	Name: guidanceKey, Place: 200, Read: exportGuidance, Check: validateGuidance, Steps: guidanceSteps,
}

func readGuidance(ctx context.Context) (*writtenGuidance, error) {
	texts, err := allGuidance(ctx)
	if err != nil {
		return nil, err
	}
	items, err := allItems(ctx)
	if err != nil {
		return nil, err
	}
	written := &writtenGuidance{map[string]*guidanceText{}, map[string][]checklistItem{}}
	for index := range texts {
		written.texts[texts[index].StageID] = &texts[index]
	}
	for _, item := range items {
		written.items[item.StageID] = append(written.items[item.StageID], item)
	}
	return written, nil
}

func (w *writtenGuidance) of(pipeline, stage, id string) *packageGuidance {
	text, items := w.texts[id], w.items[id]
	if text == nil && len(items) == 0 {
		return nil
	}
	entry := &packageGuidance{Pipeline: pipeline, Stage: stage, Items: make([]packageItem, len(items))}
	if text != nil {
		entry.Guidance = text.Guidance
	}
	for index, item := range items {
		entry.Items[index] = packageItem{Key: item.Key, Label: item.Label, Required: item.Required}
	}
	return entry
}

func exportGuidance(ctx context.Context) (any, error) {
	written, err := readGuidance(ctx)
	if err != nil || len(written.texts)+len(written.items) == 0 {
		return nil, err
	}
	pipelines, err := keyedWorkflow(ctx)
	if err != nil {
		return nil, err
	}
	var entries []packageGuidance
	for index := range pipelines {
		for _, stage := range pipelines[index].stages {
			if entry := written.of(pipelines[index].Key, stage.Key, stage.PipelineStage.ID); entry != nil {
				entries = append(entries, *entry)
			}
		}
	}
	if len(entries) == 0 {
		return nil, nil
	}
	return entries, nil
}

func validateGuidance(ctx context.Context, whole *configuration.Package, content []packageGuidance, issues *portable.Issues) error {
	existing, err := keyedWorkflow(ctx)
	if err != nil {
		return err
	}
	stages := map[string]map[string]bool{}
	for index := range existing {
		known := map[string]bool{}
		for _, stage := range existing[index].stages {
			known[stage.Key] = true
		}
		stages[existing[index].Key] = known
	}
	for _, pipeline := range packagePipelines(whole) {
		known := map[string]bool{}
		for _, stage := range pipeline.Stages {
			known[stage.Key] = true
		}
		stages[pipeline.Key] = known
	}
	seen := map[[2]string]bool{}
	for index := range content {
		entry, path := &content[index], strconv.Itoa(index)
		if known, declared := stages[entry.Pipeline]; !declared {
			issues.Add(path+".pipeline", "unknown_pipeline", "must be the key of a pipeline of the package or of the organization")
		} else if !known[entry.Stage] {
			issues.Add(path+".stage", "unknown_stage", "must be the key of a stage of the pipeline")
		}
		if place := [2]string{entry.Pipeline, entry.Stage}; seen[place] {
			issues.Add(path+".stage", "duplicated_key", "is declared more than once")
		} else {
			seen[place] = true
		}
		validateContent(entry, path, issues)
	}
	return nil
}

func validateContent(entry *packageGuidance, path string, issues *portable.Issues) {
	if utf8.RuneCountInString(entry.Guidance) > longestGuidance {
		issues.Add(path+".guidance", "invalid_guidance", guidanceProblem)
	}
	if len(entry.Items) > mostItems {
		issues.Add(path+".items", "too_many_items", itemsProblem)
	}
	keys := map[string]bool{}
	for index, item := range entry.Items {
		at := path + ".items." + strconv.Itoa(index)
		issues.Key(item.Key, at+".key", keys)
		if !validItemLabel(strings.TrimSpace(item.Label)) {
			issues.Add(at+".label", "invalid_label", itemProblem)
		}
	}
}

func (g *packageGuidance) snapshot() configuration.Snapshot {
	return configuration.Snapshot{{Name: "guidance", Value: g.Guidance}, {Name: "items", Value: g.Items}}
}

func (g *packageGuidance) merged(entry *packageGuidance) *packageGuidance {
	merged := &packageGuidance{Guidance: entry.Guidance, Items: slices.Clone(g.Items)}
	for _, item := range entry.Items {
		if known := found(merged.Items, func(known *packageItem) bool { return known.Key == item.Key }); known != nil {
			*known = item
		} else {
			merged.Items = append(merged.Items, item)
		}
	}
	return merged
}

func guidanceSteps(ctx context.Context, _ *configuration.Package, content []packageGuidance, at time.Time) ([]portable.Step, error) {
	pipelines, err := keyedWorkflow(ctx)
	if err != nil {
		return nil, err
	}
	written, err := readGuidance(ctx)
	if err != nil {
		return nil, err
	}
	steps := make([]portable.Step, len(content))
	for index := range content {
		entry := &content[index]
		label, stageID := entry.Pipeline+" / "+entry.Stage, ""
		if pipeline := pipelineKeyed(pipelines, entry.Pipeline); pipeline != nil {
			if stage := pipeline.stage(entry.Stage); stage != nil {
				label, stageID = stage.PipelineStage.Name, stage.PipelineStage.ID
			}
		}
		item := configuration.NewItem(guidanceKey, guidanceKey, entry.Pipeline+"."+entry.Stage, label)
		if current := written.of(entry.Pipeline, entry.Stage, stageID); current != nil {
			item = item.Compared(configuration.Diff(current.snapshot(), current.merged(entry).snapshot()))
		} else {
			item = item.Created(entry.snapshot().New())
		}
		steps[index] = portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
			id := run.Applied.Resolved(contract.Stages, contract.StageKey(entry.Pipeline, entry.Stage))
			if id == "" {
				id = stageID
			}
			if id == "" {
				return nil
			}
			return entry.apply(ctx, tx, id, written, clock.Moment{Time: at})
		}}
	}
	return steps, nil
}

func (g *packageGuidance) apply(ctx context.Context, tx *database.Tx, stageID string, written *writtenGuidance, at clock.Moment) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	text := &guidanceText{StageID: stageID, Guidance: strings.TrimSpace(g.Guidance), UpdatedBy: &scope.UserID, CreatedAt: at, UpdatedAt: at}
	if err := saveGuidance(ctx, tx, text); err != nil {
		return err
	}
	current, position := written.items[stageID], 0
	for _, item := range current {
		position = max(position, item.Position+1)
	}
	for _, entry := range g.Items {
		item := checklistItem{ID: clock.NewID(), StageID: stageID, Key: entry.Key, Position: position, CreatedAt: at}
		write := checklists.Insert
		if known := itemKeyed(current, entry.Key); known != nil {
			item, write = *known, checklists.Update
		} else {
			position++
		}
		item.Label, item.Required, item.UpdatedAt = strings.TrimSpace(entry.Label), entry.Required, at
		if err := write(ctx, tx, &item); err != nil {
			return err
		}
	}
	return nil
}
