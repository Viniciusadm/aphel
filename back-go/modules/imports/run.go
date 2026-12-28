package imports

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/files"
	"aphel/jobs"
	"aphel/sheet"
	"aphel/tenant"
	"aphel/text"
)

const (
	rowsAtOnce    = 200
	writersAtOnce = 4
	timeBudget    = 2 * time.Minute
	longestReason = 500
	errorColumn   = "Erros"
	ownerField    = "owner_id"

	genericFailure = "the import could not be completed"
)

type runJob struct {
	ImportID    string  `json:"import_job_id"`
	RequestedBy string  `json:"requested_by"`
	TokenID     *string `json:"api_token_id"`
}

func (j *runJob) queued(processed int64) jobs.Job {
	return jobs.Job{Kind: runKind, Payload: j, UniqueKey: fmt.Sprintf("import:%s:%d", j.ImportID, processed)}
}

func requestOf(id string, scope *access.Scope) *runJob {
	request := &runJob{ImportID: id, RequestedBy: scope.UserID}
	if scope.Token != nil {
		request.TokenID = &scope.Token.ID
	}
	return request
}

func run(ctx context.Context, reserved jobs.Reserved) error {
	var request runJob
	if err := reserved.Read(&request); err != nil {
		return err
	}
	ctx = access.With(ctx, access.System())
	err := request.run(ctx)
	if err != nil && reserved.Attempt >= reserved.MaxAttempts {
		if failure := request.fail(ctx, genericFailure); failure != nil {
			slog.ErrorContext(ctx, "failed to mark the import as failed", "import_id", request.ImportID, "error", failure)
		}
	}
	return err
}

func (j *runJob) run(system context.Context) error {
	scope, err := authority.Requester(system, j.RequestedBy, j.TokenID)
	if err != nil {
		return err
	}
	if scope == nil {
		return j.fail(system, "the requester is no longer an active member of the organization or the API token was revoked")
	}
	ctx := access.With(system, scope)
	found, err := findJob(ctx, j.ImportID)
	if err != nil || found == nil || found.CreatedBy != j.RequestedBy || found.RedactedAt != nil || found.Status == draft || found.Status.finished() {
		return err
	}
	if _, err := requireImportable(ctx, found.RecordType); err != nil {
		if isRowError(err) {
			return j.fail(system, "the requester can no longer create these records")
		}
		return err
	}
	if found.Status == queued {
		at := clock.Moment{Time: clock.Now()}
		if found.Status, found.UpdatedAt = running, at; found.StartedAt == nil {
			found.StartedAt = &at
		}
		if err := saveJob(ctx, found); err != nil {
			return err
		}
	}
	e, err := evaluatorOf(ctx, found)
	if err != nil {
		return err
	}
	return e.run(ctx, j)
}

func (e *evaluator) run(ctx context.Context, request *runJob) error {
	started, known := time.Now(), newMemory()
	for {
		rows, err := pendingRows(ctx, e.job.ID)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return e.finalize(ctx)
		}
		if err := e.batch(ctx, rows, known); err != nil {
			return err
		}
		if e.job.Totals, err = countRows(ctx, e.job.ID); err != nil {
			return err
		}
		if err := saveTotals(ctx, e.job); err != nil {
			return err
		}
		if time.Since(started) > timeBudget && e.job.Totals.Pending > 0 {
			db, err := tenant.DB(ctx)
			if err != nil {
				return err
			}
			return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
				_, err := jobs.Enqueue(ctx, tx, request.queued(e.job.processed()))
				return err
			})
		}
	}
}

func (j *runJob) fail(ctx context.Context, reason string) error {
	found, err := findJob(ctx, j.ImportID)
	if err != nil || found == nil || found.Status == draft || found.Status.finished() {
		return err
	}
	if found.Totals, err = countRows(ctx, found.ID); err != nil {
		return err
	}
	reason = text.Cut(reason, longestReason)
	at := clock.Moment{Time: clock.Now()}
	found.Status, found.Failure, found.FinishedAt, found.UpdatedAt = failed, &reason, &at, at
	return found.finish(ctx, nil, change.Mutation{
		Type: eventFailed, Payload: map[string]any{"import_job_id": found.ID, "requested_by": found.CreatedBy, "record_type": found.RecordType},
		Changes: []change.Field{{Field: "failure_reason", New: reason}},
	})
}

func (e *evaluator) finalize(ctx context.Context) (err error) {
	found := e.job
	if found.Totals, err = countRows(ctx, found.ID); err != nil {
		return err
	}
	var report *files.File
	if found.Totals.Failed > 0 {
		if report, err = found.report(ctx); err != nil {
			return err
		}
		found.ErrorFileID = &report.ID
	}
	at := clock.Moment{Time: clock.Now()}
	found.Status, found.FinishedAt, found.UpdatedAt = completed, &at, at
	totals := &found.Totals
	err = found.finish(ctx, report, change.Mutation{
		Type: eventCompleted, Payload: map[string]any{
			"import_job_id": found.ID, "requested_by": found.CreatedBy, "record_type": found.RecordType,
			"totals": map[string]any{"total": totals.Total, "imported": totals.Imported, "updated": totals.Updated, "skipped": totals.Skipped, "failed": totals.Failed},
		},
		Changes: []change.Field{{Field: "totals", New: totals}},
	})
	if err != nil && report != nil {
		files.Discard(ctx, report)
	}
	return err
}

func (j *job) report(ctx context.Context) (*files.File, error) {
	failures, err := failedRows(ctx, j.ID)
	if err != nil {
		return nil, err
	}
	lines := make([][]sheet.Cell, len(failures))
	for index, one := range failures {
		line := make([]sheet.Cell, len(j.Headers)+1)
		for place := range j.Headers {
			if place < len(one.Cells) && one.Cells[place] != "" {
				line[place] = one.Cells[place]
			}
		}
		reasons := make([]string, len(one.Errors))
		for place := range one.Errors {
			reasons[place] = one.Errors[place].describe()
		}
		line[len(j.Headers)], lines[index] = strings.Join(reasons, "; "), line
	}
	name := j.FileName
	if end := strings.LastIndexByte(name, '.'); end >= 0 {
		name = name[:end]
	}
	content := sheet.CSV(append(append([]string{}, j.Headers...), errorColumn), lines, delimiterFrom(j.Delimiter))
	return files.Put(ctx, name+"-erros.csv", csvType, content)
}
