package org_export

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/payload"
	"aphel/tenant"
	"aphel/text"
)

type request struct {
	payload.Strict
	IncludeFiles *bool `json:"include_files"`
}

type runJob struct {
	ExportID    string `json:"export_id"`
	RequestedBy string `json:"requested_by"`
}

func start(ctx context.Context, sent request) (*view, error) {
	if err := access.Require(ctx, permission); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	at := clock.Moment{Time: clock.Now()}
	added := &stored{
		ID: clock.NewID(), Status: queued, IncludeFiles: sent.IncludeFiles == nil || *sent.IncludeFiles,
		RequestedBy: scope.UserID, CreatedAt: at, UpdatedAt: at,
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return added.shown(nil), db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if busy, err := preparing(ctx, tx); err != nil {
			return err
		} else if busy {
			return fault.New(fault.Conflict, codeInProgress, "an organization export is already queued or running")
		}
		if err := rows.Insert(ctx, tx, added); err != nil {
			return err
		}
		sent := added.outcome()
		sent["include_files"] = added.IncludeFiles
		if err := change.Record(ctx, tx, change.Mutation{
			Record: added.ref(), Type: eventRequested, Payload: sent, Changes: []change.Field{{Field: "include_files", New: added.IncludeFiles}},
		}); err != nil {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, jobs.Job{
			Kind: runKind, Payload: runJob{added.ID, added.RequestedBy}, MaxAttempts: 2, UniqueKey: "organization_export:" + added.ID,
		})
		return err
	})
}

func (s *stored) outcome() map[string]any {
	return map[string]any{"export_id": s.ID, "requested_by": s.RequestedBy}
}

func load(ctx context.Context, written string) (*stored, *string, error) {
	if err := access.Require(ctx, permission); err != nil {
		return nil, nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, nil, missing()
	}
	found, name, err := find(ctx, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, name, err
}

func get(ctx context.Context, id string) (*view, error) {
	found, name, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	return found.shown(name), nil
}

func remove(ctx context.Context, id string) error {
	found, _, err := load(ctx, id)
	if err != nil {
		return err
	}
	if !found.finished() {
		return fault.New(fault.Conflict, codeInProgress, "an export that is still being prepared cannot be deleted")
	}
	return files.Retire(ctx, found.FileID, found.erase, change.Mutation{
		Record: found.ref(), Type: eventDeleted, Payload: map[string]any{"export_id": found.ID}, Changes: []change.Field{{Field: "export", Old: found.ID}},
	})
}

func prepared(ctx context.Context, id string) (*files.File, error) {
	found, _, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	if found.Status != completed || found.FileID == nil {
		return nil, fault.New(fault.Conflict, codeNotReady, "the organization export has no file to download")
	}
	file, err := files.Find(ctx, *found.FileID)
	if err == nil && file == nil {
		err = missing()
	}
	return file, err
}

func run(ctx context.Context, reserved jobs.Reserved) error {
	var job runJob
	if err := reserved.Read(&job); err != nil {
		return err
	}
	ctx = change.By(access.With(ctx, access.System()), change.Actor{Kind: "system"})
	err := job.run(ctx)
	if err == nil {
		return nil
	}
	slog.ErrorContext(ctx, "organization export failed", "export_id", job.ExportID, "error", err)
	if reserved.Attempt >= reserved.MaxAttempts {
		if failure := job.fail(ctx, genericFailure); failure != nil {
			slog.ErrorContext(ctx, "failed to mark the organization export as failed", "export_id", job.ExportID, "error", failure)
		}
	}
	return err
}

func (j *runJob) run(ctx context.Context) error {
	scope, err := authority.Requester(ctx, j.RequestedBy, nil)
	if err != nil {
		return err
	}
	if scope == nil {
		return j.fail(ctx, "the requester is no longer an active member of the organization")
	}
	ctx = access.With(ctx, scope)
	found, _, err := find(ctx, j.ExportID)
	if err != nil || found == nil || found.finished() {
		return err
	}
	if access.Require(ctx, permission) != nil {
		return j.fail(ctx, "the requester can no longer export the organization")
	}
	at := clock.Moment{Time: clock.Now()}
	found.Status, found.StartedAt, found.UpdatedAt = running, &at, at
	if err := found.save(ctx); err != nil {
		return err
	}
	return found.complete(ctx)
}

func (j *runJob) fail(ctx context.Context, reason string) error {
	found, _, err := find(ctx, j.ExportID)
	if err != nil || found == nil || found.finished() {
		return err
	}
	at, reason := clock.Moment{Time: clock.Now()}, text.Cut(reason, longestReason)
	found.Status, found.FailureReason, found.FinishedAt, found.UpdatedAt = failed, &reason, &at, at
	return files.Settle(change.By(ctx, change.Actor{Kind: "system"}), nil, found.update, change.Mutation{
		Record: found.ref(), Type: eventFailed, Payload: found.outcome(), Changes: []change.Field{{Field: "failure_reason", New: reason}},
	})
}

func (s *stored) complete(ctx context.Context) error {
	path, discard, err := temporary("aphel-org-export-*.zip")
	if err != nil {
		return err
	}
	defer discard()
	counted, err := write(ctx, s.ID, s.IncludeFiles, path)
	if err != nil {
		return err
	}
	at := clock.Moment{Time: clock.Now()}
	file, err := upload(ctx, path, "aphel-backup-"+at.Format("20060102-150405")+".zip")
	if err != nil {
		return err
	}
	s.Status, s.FileID, s.Summary, s.FinishedAt, s.UpdatedAt = completed, &file.ID, counted, &at, at
	sent := s.outcome()
	sent["file_id"], sent["summary"] = file.ID, counted
	err = files.Settle(change.By(ctx, change.Actor{Kind: "system"}), file, s.update, change.Mutation{
		Record: s.ref(), Type: eventCompleted, Payload: sent, Changes: []change.Field{{Field: "file_id", New: file.ID}, {Field: "summary", New: counted}},
	})
	if err != nil {
		files.Discard(ctx, file)
	}
	return err
}

func upload(ctx context.Context, path, name string) (*files.File, error) {
	size, sum, err := checksum(path)
	if err != nil {
		return nil, err
	}
	content, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer content.Close()
	file, err := files.PutFrom(ctx, files.TidyName(name), archiveType, content, size, sum)
	if err != nil && file != nil {
		files.Discard(ctx, file)
	}
	return file, err
}
