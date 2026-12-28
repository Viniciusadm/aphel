package exports

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/exports"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/files"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/sheet"
	"aphel/tenant"
	"aphel/text"
)

const (
	exportType = "exports.export"
	runKind    = "export.run"

	codeNotFound     = "export_not_found"
	codeNotSupported = "export_not_supported"
	codeTooLarge     = "export_too_large"
	codeInProgress   = "export_in_progress"

	eventRequested = "export.requested"
	eventDeleted   = "export.deleted"
	eventCompleted = "export.completed"
	eventFailed    = "export.failed"

	queued    = "queued"
	running   = "running"
	completed = "completed"
	failed    = "failed"

	mostRows       = 100_000
	rowsAtOnce     = 500
	longestReason  = 500
	genericFailure = "the export could not be completed"
)

type stored struct {
	ID            string         `db:"id,key"`
	RecordType    string         `db:"record_type,fixed"`
	Format        exports.Format `db:"format,fixed"`
	Status        string         `db:"status"`
	Query         exports.Query  `db:"query,fixed"`
	Columns       []string       `db:"columns,fixed"`
	FileID        *string        `db:"file_id"`
	RowCount      *int64         `db:"row_count"`
	FailureReason *string        `db:"failure_reason"`
	RequestedBy   string         `db:"requested_by,fixed"`
	CreatedAt     clock.Moment   `db:"created_at,fixed"`
	UpdatedAt     clock.Moment   `db:"updated_at"`
	FinishedAt    *clock.Moment  `db:"finished_at"`
}

type runJob struct {
	ExportID    string `json:"export_id"`
	RequestedBy string `json:"requested_by"`
}

type request struct {
	payload.Strict
	RecordType string          `json:"record_type"`
	Format     exports.Format  `json:"format"`
	Filter     json.RawMessage `json:"filter,default"`
	Sort       *string         `json:"sort"`
	Search     *string         `json:"search"`
	Archived   *string         `json:"archived"`
	Columns    []string        `json:"columns,default"`
}

type requester struct{}

func (requester) Request(ctx context.Context, wanted exports.Request) (*exports.Job, error) {
	return start(ctx, wanted)
}

func missing() error { return fault.New(fault.NotFound, codeNotFound, "export was not found") }

func (s *stored) finished() bool { return s.Status == completed || s.Status == failed }

func (s *stored) ref() *change.Ref { return &change.Ref{Type: exportType, ID: s.ID} }

func (s *stored) shown() exports.Job {
	return exports.Job{
		ID: s.ID, RecordType: s.RecordType, Format: s.Format, Status: s.Status, Columns: append([]string{}, s.Columns...), FileID: s.FileID,
		RowCount: s.RowCount, FailureReason: s.FailureReason, RequestedBy: s.RequestedBy, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt, FinishedAt: s.FinishedAt,
	}
}

func (r *request) wanted() (exports.Request, error) {
	var problems fault.Problems
	asked := exports.Query{Archived: query.WithoutArchived, Sort: []query.Sort{}}
	if written := string(r.Filter); written != "" && written != "null" {
		filter, err := query.ReadFilter(r.Filter)
		if err != nil {
			problems.Check("filter", "must be a filter group or condition")
		}
		asked.Filter = filter
	}
	switch archived := query.Archived(httpapi.Trimmed(r.Archived)); archived {
	case "":
	case query.WithoutArchived, query.WithArchived, query.OnlyArchived:
		asked.Archived = archived
	default:
		problems.Check("archived", "must be exclude, include or only")
	}
	if r.Sort != nil {
		asked.Sort = append(asked.Sort, query.ParseSort(*r.Sort)...)
	}
	if search := httpapi.Trimmed(r.Search); search != "" {
		asked.Search = &search
	}
	return exports.Request{RecordType: strings.TrimSpace(r.RecordType), Format: r.Format, Query: asked, Columns: r.Columns}, problems.Failure("invalid export")
}

func search(asked *exports.Query, limit int) *query.Query {
	return &query.Query{Filter: asked.Filter, Sort: asked.Sort, Search: httpapi.Trimmed(asked.Search), Archived: asked.Archived, Limit: limit}
}

func exportable(ctx context.Context, kind string) (*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	entity, custom := registry.Find(kind), app.Custom(kind)
	if !custom && (entity == nil || !entity.Has(exports.Exportable)) {
		return nil, fault.Newf(fault.Validation, codeNotSupported, "%s records cannot be exported", kind)
	}
	permission := access.Permission(kind + ".export")
	if !custom {
		permission = entity.Action("export")
	}
	if permission == "" {
		return nil, fault.New(fault.Validation, codeNotSupported, "unsupported record type")
	}
	if err := access.Require(ctx, permission); err != nil {
		return nil, err
	}
	return registry.Require(kind)
}

func start(ctx context.Context, wanted exports.Request) (*exports.Job, error) {
	entity, err := exportable(ctx, wanted.RecordType)
	if err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return nil, err
	}
	columns, err := columnsOf(set, wanted.Columns)
	if err != nil {
		return nil, err
	}
	_, total, err := query.List(ctx, entity, search(&wanted.Query, 1))
	if err != nil {
		return nil, err
	}
	if total > mostRows {
		return nil, fault.Newf(fault.Validation, codeTooLarge, "exports are limited to %d records; narrow the filter", mostRows)
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	at := clock.Moment{Time: clock.Now()}
	added := &stored{
		ID: clock.NewID(), RecordType: entity.Type, Format: wanted.Format, Status: queued, Query: wanted.Query,
		Columns: make([]string, len(columns)), RequestedBy: scope.UserID, CreatedAt: at, UpdatedAt: at,
	}
	for index := range columns {
		added.Columns[index] = columns[index].key
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	shown := added.shown()
	return &shown, db.Transaction(ctx, func(tx *database.Tx) error {
		if err := rows.Insert(ctx, tx, added); err != nil {
			return err
		}
		if err := change.Audit(ctx, tx, change.Mutation{Record: added.ref(), Type: eventRequested, Changes: []change.Field{
			{Field: "record_type", New: added.RecordType}, {Field: "format", New: added.Format}, {Field: "columns", New: added.Columns},
			{Field: "query", New: wanted.Query}, {Field: "estimated_rows", New: total},
		}}); err != nil {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: runKind, Payload: runJob{added.ID, added.RequestedBy}, UniqueKey: "export:" + added.ID})
		return err
	})
}

func load(ctx context.Context, written string) (*stored, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missing()
	}
	found, err := find(ctx, id)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if found == nil || found.RequestedBy != scope.UserID {
		return nil, missing()
	}
	return found, nil
}

func get(ctx context.Context, id string) (*exports.Job, error) {
	found, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	shown := found.shown()
	return &shown, nil
}

func remove(ctx context.Context, id string) error {
	found, err := load(ctx, id)
	if err != nil {
		return err
	}
	if !found.finished() {
		return fault.New(fault.Conflict, codeInProgress, "an export that is still being prepared cannot be deleted")
	}
	var file *files.File
	if found.FileID != nil {
		if file, err = files.Find(ctx, *found.FileID); err != nil && fault.From(err).Kind != fault.NotFound {
			return err
		}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	err = db.Transaction(ctx, func(tx *database.Tx) error {
		if err := found.erase(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: found.ref(), Type: eventDeleted, Payload: map[string]any{"export_id": found.ID}, Changes: []change.Field{{Field: "export", Old: found.ID}},
		})
	})
	if err == nil && file != nil {
		files.Discard(ctx, file)
	}
	return err
}

func Run(ctx context.Context, reserved jobs.Reserved) error {
	var job runJob
	if err := reserved.Read(&job); err != nil {
		return err
	}
	ctx = change.By(access.With(ctx, access.System()), change.Actor{Kind: "system"})
	err := job.run(ctx)
	if err != nil && reserved.Attempt >= reserved.MaxAttempts {
		if failure := job.fail(ctx, genericFailure); failure != nil {
			slog.ErrorContext(ctx, "failed to mark the export as failed", "export_id", job.ExportID, "error", failure)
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
	found, err := find(ctx, j.ExportID)
	if err != nil || found == nil || found.finished() || found.RequestedBy != j.RequestedBy {
		return err
	}
	entity, err := exportable(ctx, found.RecordType)
	if err != nil {
		return j.fail(ctx, "the requester can no longer export these records")
	}
	found.Status, found.UpdatedAt = running, clock.Moment{Time: clock.Now()}
	if err := found.save(ctx); err != nil {
		return err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return err
	}
	columns, err := columnsOf(set, found.Columns)
	if err != nil {
		if columns, err = remaining(set, found.Columns); err != nil {
			return err
		}
		if len(columns) == 0 {
			return j.fail(ctx, "the requested columns are no longer accessible")
		}
	}
	lines, err := collect(ctx, set, &found.Query, columns)
	if problem := fault.From(err); err != nil && (len(problem.Fields) > 0 || problem.Code != "" && problem.Details == nil) {
		return j.fail(ctx, problem.Error())
	}
	if err != nil {
		return err
	}
	return found.complete(ctx, columns, lines)
}

func remaining(set *fields.Set, wanted []string) ([]column, error) {
	var available []string
	for _, key := range wanted {
		if key == idColumn || set.Active(key) != nil {
			available = append(available, key)
		}
	}
	if len(available) == 0 {
		return nil, nil
	}
	return columnsOf(set, available)
}

func (j *runJob) fail(ctx context.Context, reason string) error {
	found, err := find(ctx, j.ExportID)
	if err != nil || found == nil || found.finished() {
		return err
	}
	at, reason := clock.Moment{Time: clock.Now()}, text.Cut(reason, longestReason)
	found.Status, found.FailureReason, found.FinishedAt, found.UpdatedAt = failed, &reason, &at, at
	return found.settle(ctx, nil, change.Mutation{
		Record: found.ref(), Type: eventFailed, Payload: found.outcome(), Changes: []change.Field{{Field: "failure_reason", New: reason}},
	})
}

func (s *stored) outcome() map[string]any {
	return map[string]any{"export_id": s.ID, "requested_by": s.RequestedBy, "record_type": s.RecordType, "format": s.Format}
}

func (s *stored) complete(ctx context.Context, columns []column, lines [][]sheet.Cell) error {
	content, err := encode(s.Format, columns, lines)
	if err != nil {
		return err
	}
	at, count := clock.Moment{Time: clock.Now()}, int64(len(lines))
	file, err := files.Put(ctx, s.RecordType+"-"+at.Format("20060102-150405")+"."+string(s.Format), s.Format.MIME(), content)
	if err != nil {
		return err
	}
	s.Status, s.FileID, s.RowCount, s.FinishedAt, s.UpdatedAt = completed, &file.ID, &count, &at, at
	sent := s.outcome()
	sent["file_id"], sent["row_count"] = file.ID, count
	err = s.settle(ctx, file, change.Mutation{
		Record: s.ref(), Type: eventCompleted, Payload: sent, Changes: []change.Field{{Field: "file_id", New: file.ID}, {Field: "row_count", New: count}},
	})
	if err != nil {
		files.Discard(ctx, file)
	}
	return err
}

func (s *stored) settle(ctx context.Context, file *files.File, mutation change.Mutation) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(tx *database.Tx) error {
		if file != nil {
			if err := files.Register(ctx, tx, file); err != nil {
				return err
			}
		}
		if err := rows.Update(ctx, tx, s); err != nil {
			return err
		}
		return change.Record(ctx, tx, mutation)
	})
}

func (s *stored) save(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return rows.Update(ctx, db, s)
}
