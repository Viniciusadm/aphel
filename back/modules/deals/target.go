package deals

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/record"
)

const (
	stageInactive   = "stage is not active"
	reasonRequired  = "is required to lose a deal"
	reasonForbidden = "only lost deals have a lost reason"
	noStageOfKind   = "the pipeline has no active stage of this kind"
	pipelineUnknown = "pipeline was not found"
)

type target struct {
	stage  *workflow.PipelineStage
	reason *workflow.Reason
	note   *string
}

type asking struct {
	*details
	catalog workflow.Catalog
	scope   *access.Scope
	old     record.Values
}

func statusOf(kind workflow.Kind) string {
	switch kind {
	case workflow.Done:
		return won
	case workflow.Canceled:
		return lost
	}
	return open
}

func kindOf(status string) workflow.Kind {
	switch status {
	case won:
		return workflow.Done
	case lost:
		return workflow.Canceled
	}
	return workflow.Open
}

func written(values record.Values, key string) string {
	text, _ := values[key].(string)
	return strings.TrimSpace(text)
}

func (d *details) wanted(key string) string {
	if !d.given[key] {
		return ""
	}
	return written(d.asked, key)
}

func (d *details) target(ctx context.Context, old record.Values) (*target, error) {
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	a := &asking{d, catalog, scope, old}
	stage, err := a.stage(ctx)
	if err != nil || stage == nil {
		return nil, err
	}
	found := &target{stage: stage}
	if err := a.losing(ctx, found); err != nil {
		return nil, err
	}
	if !stage.Active && stage.ID != old[stageField] {
		d.problems.Check(stageField, stageInactive)
	}
	if stage.PipelineID != old[pipelineField] {
		pipeline, err := catalog.Pipeline(ctx, stage.PipelineID)
		if err != nil {
			return nil, err
		}
		if pipeline == nil || !pipeline.Active {
			d.problems.Check(pipelineField, "pipeline is not active")
		}
	}
	_, err = d.origin(ctx, catalog, old)
	return found, err
}

func (a *asking) visiblePipeline(ctx context.Context, written string) (*workflow.Pipeline, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, nil
	}
	pipeline, err := a.catalog.Pipeline(ctx, id)
	if err != nil || pipeline == nil || pipeline.RecordType != kind || !pipeline.VisibleTo(a.scope) {
		return nil, err
	}
	return pipeline, nil
}

func (a *asking) visibleStage(ctx context.Context, written string) (*workflow.PipelineStage, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, nil
	}
	stage, err := a.catalog.Stage(ctx, id)
	if err != nil || stage == nil {
		return nil, err
	}
	pipeline, err := a.visiblePipeline(ctx, stage.PipelineID)
	if err != nil || pipeline == nil {
		return nil, err
	}
	return stage, nil
}

func (a *asking) requestedPipeline(ctx context.Context) (*workflow.Pipeline, error) {
	asked := a.wanted(pipelineField)
	if asked == "" {
		return nil, nil
	}
	if _, valid := clock.ParseID(asked); !valid {
		a.problems.Check(pipelineField, "must be a valid id")
		return nil, nil
	}
	pipeline, err := a.visiblePipeline(ctx, asked)
	if err == nil && pipeline == nil {
		a.problems.Check(pipelineField, pipelineUnknown)
	}
	return pipeline, err
}

func (a *asking) stage(ctx context.Context) (*workflow.PipelineStage, error) {
	state := a.wanted(statusField)
	if state != "" && !slices.Contains(status("").Choices(), state) {
		a.problems.Check(statusField, "must be open, won or lost")
		state = ""
	}
	pipeline, err := a.requestedPipeline(ctx)
	if err != nil {
		return nil, err
	}
	asked := a.wanted(stageField)
	if asked == "" {
		return a.implied(ctx, state, pipeline)
	}
	stage, err := a.visibleStage(ctx, asked)
	if err != nil {
		return nil, err
	}
	if stage == nil {
		a.problems.Check(stageField, "stage was not found")
		return nil, nil
	}
	if pipeline != nil && stage.PipelineID != pipeline.ID {
		a.problems.Check(pipelineField, "must be the pipeline of the stage")
	}
	if state != "" && statusOf(stage.Kind) != state {
		a.problems.Check(statusField, "does not match the kind of the stage")
	}
	return stage, nil
}

func (a *asking) implied(ctx context.Context, state string, pipeline *workflow.Pipeline) (*workflow.PipelineStage, error) {
	creating := len(a.old) == 0
	moved := creating || pipeline != nil && pipeline.ID != a.old[pipelineField] || state != "" && state != a.old[statusField]
	if !moved {
		if a.old[statusField] == lost && (a.given[reasonField] || a.given[noteField]) {
			return a.catalog.Stage(ctx, written(a.old, stageField))
		}
		if a.given[reasonField] && a.asked[reasonField] != nil {
			a.problems.Check(reasonField, reasonForbidden)
		}
		return nil, nil
	}
	if pipeline == nil {
		var err error
		if creating {
			pipeline, err = a.defaultPipeline(ctx)
		} else {
			pipeline, err = a.catalog.Pipeline(ctx, written(a.old, pipelineField))
		}
		if err != nil {
			return nil, err
		}
	}
	if pipeline == nil {
		a.homeless = true
		return nil, nil
	}
	wanted := workflow.Open
	switch {
	case state != "":
		wanted = kindOf(state)
	case !creating:
		current, err := a.origin(ctx, a.catalog, a.old)
		if err != nil {
			return nil, err
		}
		wanted = current.Kind
	}
	stages, err := a.catalog.Stages(ctx, pipeline.ID)
	if err != nil {
		return nil, err
	}
	first := workflow.FirstActive(stages, wanted)
	if first == nil {
		a.problems.Check(stageField, noStageOfKind)
	}
	return first, nil
}

func (a *asking) defaultPipeline(ctx context.Context) (*workflow.Pipeline, error) {
	return usualPipeline(ctx, a.catalog, a.scope)
}

func usualPipeline(ctx context.Context, catalog workflow.Catalog, scope *access.Scope) (*workflow.Pipeline, error) {
	if workflow.SeesEveryPipeline(scope) {
		return catalog.DefaultPipeline(ctx, kind)
	}
	pipelines, err := catalog.Pipelines(ctx, kind)
	if err != nil {
		return nil, err
	}
	var first *workflow.Pipeline
	for index := range pipelines {
		known := &pipelines[index]
		if !known.Active || !known.VisibleTo(scope) {
			continue
		}
		if known.IsDefault {
			return known, nil
		}
		if first == nil || cmp.Or(cmp.Compare(known.Position, first.Position), cmp.Compare(known.ID, first.ID)) < 0 {
			first = known
		}
	}
	return first, nil
}

func (a *asking) losing(ctx context.Context, found *target) error {
	asked, given := a.asked[reasonField], a.given[reasonField]
	if found.stage.Kind != workflow.Canceled {
		if given && asked != nil {
			a.problems.Check(reasonField, reasonForbidden)
		}
		return nil
	}
	current := written(a.old, reasonField)
	id := current
	if given {
		id, _ = clock.ParseID(written(a.asked, reasonField))
	}
	note := a.before.note
	if a.given[noteField] {
		note = nil
		if text := written(a.asked, noteField); utf8.RuneCountInString(text) > longestNote {
			a.problems.Check(noteField, "must have at most 5000 characters")
		} else if text != "" {
			note = &text
		}
	}
	if id == "" {
		a.problems.Check(reasonField, reasonRequired)
		return nil
	}
	reason, err := a.catalog.LostReason(ctx, id)
	if err != nil {
		return err
	}
	if reason == nil || !reason.Active && reason.ID != current {
		a.problems.Check(reasonField, "must be an active lost reason")
		return nil
	}
	found.reason, found.note = reason, note
	return nil
}

func (d *details) enter(values, old record.Values, found *target, now time.Time) {
	stage, state := found.stage, statusOf(found.stage.Kind)
	if !stage.Active && stage.ID != old[stageField] {
		d.problems.Check(stageField, stageInactive)
		return
	}
	d.stageChanged, d.statusChanged = stage.ID != old[stageField], state != old[statusField]
	if len(old) == 0 {
		d.statusChanged = state != open
	}
	if state == lost && found.reason == nil {
		d.stageChanged, d.statusChanged = false, false
		d.problems.Check(reasonField, reasonRequired)
		return
	}
	if !d.stageChanged && !d.statusChanged && state != lost {
		return
	}
	values[reasonField], d.after.note = nil, nil
	if state == lost {
		values[reasonField], d.after.note = found.reason.ID, found.note
	}
	switch {
	case state == open:
		d.after.closedAt = nil
	case d.statusChanged:
		d.after.closedAt = &now
	}
	if d.stageChanged {
		d.after.enteredAt = now
	}
	values[pipelineField], values[stageField], values[statusField] = stage.PipelineID, stage.ID, state
}

func (d *details) origin(ctx context.Context, catalog workflow.Catalog, old record.Values) (*workflow.PipelineStage, error) {
	if d.from != nil || len(old) == 0 {
		return d.from, nil
	}
	id := written(old, stageField)
	stage, err := catalog.Stage(ctx, id)
	if err != nil {
		return nil, err
	}
	if stage == nil {
		stage = &workflow.PipelineStage{ID: id, Name: id, Kind: kindOf(written(old, statusField))}
	}
	d.from = stage
	return stage, nil
}

func homeless() error {
	return fault.New(fault.Conflict, "no_default_pipeline", "the organization has no pipeline")
}
