package renewals

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/workflow"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/records"
	"aphel/tenant"
)

type ownerMode string

const (
	originalOwner ownerMode = "original"
	noOwner       ownerMode = "none"

	usualDays     = 30
	mostDays      = 365
	usualPrefix   = "Renovação: "
	longestPrefix = 60
)

func (ownerMode) Choices() []string { return []string{string(originalOwner), string(noOwner)} }

type settings struct {
	PipelineID       string        `json:"pipeline_id" db:"pipeline_id,key"`
	Configured       bool          `json:"configured"`
	Enabled          bool          `json:"is_enabled" db:"is_enabled,audit"`
	DaysBefore       uint16        `json:"days_before" db:"days_before,audit"`
	TargetPipelineID string        `json:"target_pipeline_id" db:"target_pipeline_id,audit"`
	TargetStageID    string        `json:"target_stage_id" db:"target_stage_id,audit"`
	Prefix           string        `json:"title_prefix" db:"title_prefix,audit"`
	Owner            ownerMode     `json:"owner_mode" db:"owner_mode,audit"`
	UpdatedBy        *string       `json:"updated_by" db:"updated_by"`
	CreatedAt        clock.Moment  `json:"-" db:"created_at,fixed"`
	UpdatedAt        *clock.Moment `json:"updated_at" db:"updated_at"`
}

type RenewalSettingsRequest struct {
	Enabled          *bool      `json:"is_enabled"`
	DaysBefore       *int64     `json:"days_before"`
	TargetPipelineID *string    `json:"target_pipeline_id"`
	TargetStageID    *string    `json:"target_stage_id"`
	Prefix           *string    `json:"title_prefix"`
	Owner            *ownerMode `json:"owner_mode"`
}

func openStage(ctx context.Context, catalog workflow.Catalog, pipelineID string) (string, error) {
	stages, err := catalog.Stages(ctx, pipelineID)
	if err != nil {
		return "", err
	}
	if first := workflow.FirstActive(stages, workflow.Open); first != nil {
		return first.ID, nil
	}
	return uuid.Nil.String(), nil
}

func managedPipeline(ctx context.Context, written string) (*workflow.Pipeline, workflow.Catalog, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, nil, workflow.PipelineMissing()
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, nil, err
	}
	pipeline, err := catalog.Pipeline(ctx, id)
	if err == nil && pipeline == nil {
		err = workflow.PipelineMissing()
	}
	return pipeline, catalog, err
}

func usual(ctx context.Context, catalog workflow.Catalog, pipelineID string) (*settings, error) {
	stage, err := openStage(ctx, catalog, pipelineID)
	return &settings{
		PipelineID: pipelineID, DaysBefore: usualDays, TargetPipelineID: pipelineID, TargetStageID: stage, Prefix: usualPrefix, Owner: originalOwner,
	}, err
}

func get(ctx context.Context, written string) (*settings, error) {
	pipeline, catalog, err := managedPipeline(ctx, written)
	if err != nil {
		return nil, err
	}
	if found, err := find(ctx, pipeline.ID); err != nil || found != nil {
		return found, err
	}
	return usual(ctx, catalog, pipeline.ID)
}

func list(ctx context.Context) ([]settings, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	return saved(ctx, "")
}

func update(ctx context.Context, written string, expected *time.Time, request *RenewalSettingsRequest) (*settings, error) {
	pipeline, catalog, err := managedPipeline(ctx, written)
	if err != nil {
		return nil, err
	}
	current, err := find(ctx, pipeline.ID)
	if err != nil {
		return nil, err
	}
	base := current
	if current != nil {
		if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
			return nil, err
		}
	} else if base, err = usual(ctx, catalog, pipeline.ID); err != nil {
		return nil, err
	}
	next, err := base.with(ctx, catalog, request)
	if err != nil {
		return nil, err
	}
	changes := table.Changes(current, next)
	if current != nil && len(changes) == 0 {
		return current, nil
	}
	now := clock.Moment{Time: clock.Now()}
	next.Configured, next.UpdatedBy, next.UpdatedAt = true, records.Creator(ctx), &now
	if current == nil {
		next.CreatedAt = now
	}
	payload := records.ChangesPayload(changes).(map[string]any)
	payload["pipeline"], payload["settings"] = pipeline.Ref(), next.snapshot()
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return next, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := next.save(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: workflow.Pipelines, ID: pipeline.ID}, Type: "pipeline.renewal_updated", Payload: payload, Changes: changes,
		})
	})
}

func (s *settings) snapshot() map[string]any {
	return map[string]any{
		"is_enabled": s.Enabled, "days_before": s.DaysBefore, "target_pipeline_id": s.TargetPipelineID, "target_stage_id": s.TargetStageID, "title_prefix": s.Prefix, "owner_mode": s.Owner,
	}
}

func (s *settings) with(ctx context.Context, catalog workflow.Catalog, request *RenewalSettingsRequest) (*settings, error) {
	next, problems := *s, fault.Problems{}
	if request.Enabled != nil {
		next.Enabled = *request.Enabled
	}
	if days := request.DaysBefore; days != nil {
		if *days < 0 || *days > mostDays {
			problems.Check("days_before", fmt.Sprintf("must be between 0 and %d", mostDays))
		} else {
			next.DaysBefore = uint16(*days)
		}
	}
	if request.Prefix != nil {
		if utf8.RuneCountInString(*request.Prefix) > longestPrefix {
			problems.Check("title_prefix", fmt.Sprintf("must have at most %d characters", longestPrefix))
		} else {
			next.Prefix = *request.Prefix
		}
	}
	if request.Owner != nil {
		next.Owner = *request.Owner
	}
	if err := next.aim(ctx, catalog, request, &problems); err != nil {
		return nil, err
	}
	return &next, problems.Failure("invalid renewal settings")
}

func (s *settings) aim(ctx context.Context, catalog workflow.Catalog, request *RenewalSettingsRequest, problems *fault.Problems) error {
	const stageField = "target_stage_id"
	if request.TargetPipelineID != nil {
		var target *workflow.Pipeline
		if id, valid := clock.ParseID(*request.TargetPipelineID); valid {
			var err error
			if target, err = catalog.Pipeline(ctx, id); err != nil {
				return err
			}
		}
		switch {
		case target == nil:
			problems.Check("target_pipeline_id", "pipeline was not found")
		case target.ID != s.TargetPipelineID:
			s.TargetPipelineID = target.ID
			if request.TargetStageID == nil {
				var err error
				if s.TargetStageID, err = openStage(ctx, catalog, target.ID); err != nil {
					return err
				}
			}
		}
	}
	if request.TargetStageID != nil {
		id, valid := clock.ParseID(*request.TargetStageID)
		if !valid {
			problems.Check(stageField, "must be a valid id")
			return nil
		}
		s.TargetStageID = id
	}
	stage, err := catalog.Stage(ctx, s.TargetStageID)
	switch {
	case err != nil:
		return err
	case stage == nil:
		problems.Check(stageField, "the target pipeline has no active open stage")
	case stage.PipelineID != s.TargetPipelineID:
		problems.Check(stageField, "must be a stage of the target pipeline")
	case stage.Kind != workflow.Open || !stage.Active:
		problems.Check(stageField, "must be an active open stage")
	}
	return nil
}
