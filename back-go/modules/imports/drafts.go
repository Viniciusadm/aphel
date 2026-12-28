package imports

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/imports"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/module"
	"aphel/query"
	"aphel/tenant"
)

const mostReported = 200

type drafts struct{}

func (drafts) CreatePermission(ctx context.Context, kind string) (access.Permission, bool) {
	entity, err := importable(ctx, kind)
	if err != nil || entity == nil || entity.Create == "" {
		return "", false
	}
	return entity.Create, true
}

func (drafts) Create(ctx context.Context, sent imports.Draft) (*imports.Job, error) {
	return create(ctx, &sent)
}

func (drafts) Configure(ctx context.Context, id string, mapping []*string, preferred imports.DuplicateKey) (*imports.Job, error) {
	found, err := visible(ctx, id)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(found.RecordType)
	if err != nil {
		return nil, err
	}
	options := defaultOptions(entity)
	if supports(preferred, entity) {
		options.DuplicateKey = preferred
	}
	return configure(ctx, id, mapping, options)
}

type sources struct{}

func (sources) Parse(content []byte) (*imports.Source, error) { return parse(content) }

func (sources) RecordByLabel(ctx context.Context, kind, label string) (string, error) {
	_, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled {
		return "", err
	}
	return recordByLabel(ctx, kind, label)
}

func (sources) MemberByEmail(ctx context.Context, email string) (string, error) {
	return memberByEmail(ctx, email)
}

type rowReport struct {
	Index  int        `json:"row_index"`
	Errors []rowError `json:"errors"`
}

type validation struct {
	Total   int         `json:"total_rows"`
	Valid   int         `json:"valid_rows"`
	Invalid int         `json:"invalid_rows"`
	Rows    []rowReport `json:"rows"`
}

func evaluatorOf(ctx context.Context, found *job) (*evaluator, error) {
	known, err := surroundingsOf(ctx, found.RecordType)
	if err != nil {
		return nil, err
	}
	zone, err := query.Zone(ctx)
	return &evaluator{known, found, zone}, err
}

func (j *job) content(ctx context.Context) (*imports.Source, error) {
	if j.FileID == nil {
		return nil, fault.New(fault.Conflict, codeNotRetryable, "the original import file was removed by a privacy request")
	}
	kept, err := storedFiles(ctx, []string{*j.FileID})
	if err != nil {
		return nil, err
	}
	if len(kept) == 0 {
		return nil, fault.New(fault.NotFound, codeNotFound, "the import file was removed")
	}
	content, err := kept[0].Read(ctx)
	if err != nil {
		return nil, err
	}
	return parse(content)
}

func validate(ctx context.Context, id string) (*validation, error) {
	found, err := owned(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := requireImportable(ctx, found.RecordType); err != nil {
		return nil, err
	}
	source, err := found.content(ctx)
	if err != nil {
		return nil, err
	}
	e, err := evaluatorOf(ctx, found)
	if err != nil {
		return nil, err
	}
	report, known := &validation{Total: len(source.Rows), Rows: []rowReport{}}, newMemory()
	for _, line := range source.Rows {
		problems, err := e.check(ctx, line.Cells, known)
		if err != nil {
			return nil, err
		}
		if len(problems) == 0 {
			report.Valid++
			continue
		}
		if report.Invalid++; len(report.Rows) < mostReported {
			report.Rows = append(report.Rows, rowReport{line.Index, problems})
		}
	}
	return report, nil
}

func (e *evaluator) check(ctx context.Context, cells []string, known *memory) ([]rowError, error) {
	plan := e.plan(cells)
	if len(plan.missing) > 0 {
		existing := ""
		if e.job.updates() {
			var err error
			if existing, err = e.existing(ctx, e.duplicate(plan)); err != nil {
				return nil, err
			}
		}
		if existing == "" {
			plan.errors = append(plan.errors, plan.missing...)
		}
	}
	if len(plan.errors) > 0 {
		return plan.errors, nil
	}
	err := e.resolve(ctx, plan, known, false)
	return plan.errors, err
}

func (s *surroundings) complete(found *job) error {
	mapped := map[string]bool{}
	for _, key := range found.Mapping {
		if key != nil {
			mapped[*key] = true
		}
	}
	var problems fault.Problems
	if len(mapped) == 0 {
		problems.Check("mapping", "map at least one column")
	}
	for index := range s.targets {
		known := &s.targets[index]
		if known.Required && !found.updates() && !mapped[known.Key] && (known.SatisfiedBy == nil || !mapped[*known.SatisfiedBy]) {
			problems.Check("mapping", "the required field "+known.Label+" is not mapped")
		}
	}
	return problems.Failure("incomplete import mapping")
}

func start(ctx context.Context, id string) (*imports.Job, error) {
	found, err := owned(ctx, id)
	if err != nil {
		return nil, err
	}
	entity, err := requireImportable(ctx, found.RecordType)
	if err != nil {
		return nil, err
	}
	if found.Status != draft {
		return nil, notEditable()
	}
	if found.updates() && entity.Update != "" {
		if err := access.Require(ctx, entity.Update); err != nil {
			return nil, err
		}
	}
	known, err := surroundingsOf(ctx, found.RecordType)
	if err != nil {
		return nil, err
	}
	if err := known.complete(found); err != nil {
		return nil, err
	}
	source, err := found.content(ctx)
	if err != nil {
		return nil, err
	}
	total := int64(len(source.Rows))
	found.Status, found.RowCount, found.Totals, found.UpdatedAt = queued, len(source.Rows), imports.Totals{Total: total, Pending: total}, clock.Moment{Time: clock.Now()}
	err = found.enqueue(ctx, 0, change.Mutation{Type: eventStarted, Changes: []change.Field{
		{Field: "record_type", New: found.RecordType}, {Field: "file_name", New: found.FileName}, {Field: "rows", New: found.RowCount},
		{Field: "mapping", New: found.Mapping}, {Field: "options", New: found.Options},
	}}, func(ctx context.Context, tx *database.Tx) error { return insertRows(ctx, tx, found.ID, source.Rows) })
	if err != nil {
		return nil, err
	}
	return known.view(found), nil
}

func (j *job) enqueue(ctx context.Context, processed int64, noted change.Mutation, before func(context.Context, *database.Tx) error) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	noted.Record = j.ref()
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := before(ctx, tx); err != nil {
			return err
		}
		if err := j.save(ctx, tx); err != nil {
			return err
		}
		if err := change.Audit(ctx, tx, noted); err != nil {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, requestOf(j.ID, scope).queued(processed))
		return err
	})
}

func retry(ctx context.Context, id string) (*imports.Job, error) {
	found, err := owned(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := requireImportable(ctx, found.RecordType); err != nil {
		return nil, err
	}
	if found.RedactedAt != nil || !found.Status.finished() || found.Totals.Failed == 0 {
		return nil, fault.New(fault.Conflict, codeNotRetryable, "only finished imports with failed rows can be retried")
	}
	count := found.Totals.Failed
	found.Totals.Failed, found.Totals.Pending = 0, found.Totals.Pending+count
	found.Status, found.ErrorFileID, found.Failure, found.FinishedAt, found.UpdatedAt = queued, nil, nil, nil, clock.Moment{Time: clock.Now()}
	err = found.enqueue(ctx, found.processed(), change.Mutation{Type: eventRetried, Changes: []change.Field{{Field: "rows", New: count}}}, func(ctx context.Context, tx *database.Tx) error {
		return resetFailed(ctx, tx, found.ID)
	})
	if err != nil {
		return nil, err
	}
	known, err := surroundingsOf(ctx, found.RecordType)
	if err != nil {
		return nil, err
	}
	return known.view(found), nil
}

func remove(ctx context.Context, id string) error {
	found, err := owned(ctx, id)
	if err != nil {
		return err
	}
	if found.Status == queued || found.Status == running {
		return fault.New(fault.Conflict, codeInProgress, "an import that is still running cannot be deleted")
	}
	var ids []string
	for _, file := range []*string{found.FileID, found.ErrorFileID} {
		if file != nil {
			ids = append(ids, *file)
		}
	}
	kept, err := storedFiles(ctx, ids)
	if err != nil {
		return err
	}
	if err := found.remove(ctx, ids); err != nil {
		return err
	}
	files.Discard(ctx, kept...)
	return nil
}
