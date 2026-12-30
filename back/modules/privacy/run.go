package privacy

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/privacy"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/text"
)

const (
	requesterInactive   = "the requester is no longer an active member of the organization"
	requesterNotAllowed = "the requester no longer has the privacy.manage permission"
	genericFailure      = "the privacy request could not be completed"
	partialFailure      = "some items could not be processed; see the report and run a new request for the remaining data"
)

type runJob struct {
	RequestID   string `json:"request_id"`
	RequestedBy string `json:"requested_by"`
}

type outcome struct {
	report *report
	file   *files.File
}

func affectedIn(data any) int {
	answered, _ := data.(map[string]any)
	switch affected := answered["affected"].(type) {
	case json.Number:
		count, err := affected.Int64()
		if err == nil && count > 0 {
			return int(count)
		}
	case float64:
		if affected > 0 && affected == float64(int(affected)) {
			return int(affected)
		}
	case int:
		return max(affected, 0)
	}
	return 0
}

func runRequest(ctx context.Context, reserved jobs.Reserved) error {
	var job runJob
	if err := reserved.Read(&job); err != nil {
		return err
	}
	ctx = bySystem(ctx)
	err := job.run(ctx)
	if err != nil && reserved.Attempt >= reserved.MaxAttempts {
		if failure := job.fail(ctx, genericFailure, nil); failure != nil {
			slog.ErrorContext(ctx, "failed to mark the privacy request as failed", "request_id", job.RequestID, "error", failure)
		}
	}
	return err
}

func permanent(err error) bool {
	var problem *fault.Error
	if !errors.As(err, &problem) {
		return false
	}
	return problem.Code != "" || problem.Kind == fault.Validation || problem.Kind == fault.NotFound || problem.Kind == fault.Forbidden
}

func (j *runJob) run(ctx context.Context) error {
	scope, err := authority.Requester(ctx, j.RequestedBy, nil)
	if err != nil {
		return err
	}
	if scope == nil {
		return j.fail(ctx, requesterInactive, nil)
	}
	if scope.Require(access.PrivacyManage) != nil {
		return j.fail(ctx, requesterNotAllowed, nil)
	}
	ctx = access.With(ctx, scope)
	found, err := find(ctx, j.RequestID)
	if err != nil || found == nil || found.Status != processing {
		return err
	}
	var result *outcome
	if found.Kind == contract.Export {
		result, err = found.export(ctx)
	} else {
		result, err = found.erase(ctx)
	}
	switch {
	case err != nil && permanent(err):
		return j.fail(ctx, err.Error(), nil)
	case err != nil:
		return err
	case result.report.Errors > 0:
		if result.file != nil {
			files.Discard(ctx, result.file)
		}
		return j.fail(ctx, partialFailure, result.report)
	}
	return j.finish(ctx, found, result)
}

func (j *runJob) finish(ctx context.Context, found *stored, result *outcome) error {
	now := clock.Moment{Time: clock.Now()}
	found.Result, found.FinishedAt, found.UpdatedAt = result.report, &now, now
	if result.file != nil {
		found.FileID = &result.file.ID
	}
	err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if result.file != nil {
			if err := files.Register(ctx, tx, result.file); err != nil {
				return err
			}
		}
		return found.move(ctx, tx, completed, requestCompleted,
			map[string]any{"requested_by": j.RequestedBy, "file_id": found.FileID, "result": found.Result}, change.Field{Field: "result", New: found.Result})
	})
	if err != nil && result.file != nil {
		files.Discard(ctx, result.file)
	}
	return settled(err)
}

func settled(err error) error {
	if fault.Is(err, codeNotPending) {
		return nil
	}
	return err
}

func (j *runJob) fail(ctx context.Context, reason string, result *report) error {
	found, err := find(ctx, j.RequestID)
	if err != nil || found == nil || found.Status != processing {
		return err
	}
	now, reason := clock.Moment{Time: clock.Now()}, text.Cut(reason, longestReason)
	found.FailureReason, found.Result, found.FinishedAt, found.UpdatedAt = &reason, result, &now, now
	return settled(transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return found.move(ctx, tx, failed, requestFailed, map[string]any{"requested_by": j.RequestedBy, "result": result}, change.Field{Field: "failure_reason", New: reason})
	}))
}
