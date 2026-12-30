package imports

import (
	"context"
	"encoding/json"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/imports"
	"aphel/fault"
	"aphel/fields"
	"aphel/files"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

const (
	jobType = "imports.import"
	runKind = "import.run"
	origin  = "import"

	eventStarted   = "import.started"
	eventCompleted = "import.completed"
	eventFailed    = "import.failed"
	eventRetried   = "import.retried"
	eventDeleted   = "import.deleted"

	codeNotFound     = "import_not_found"
	codeNotSupported = "import_not_supported"
	codeNotEditable  = "import_not_editable"
	codeNotRetryable = "import_not_retryable"
	codeInProgress   = "import_in_progress"
)

type status string

const (
	draft     status = "draft"
	queued    status = "queued"
	running   status = "running"
	completed status = "completed"
	failed    status = "failed"
)

func (s status) finished() bool { return s == completed || s == failed }

type previewRow imports.Row

func (r previewRow) MarshalJSON() ([]byte, error) { return payload.Encode([]any{r.Index, r.Cells}) }

func (r *previewRow) UnmarshalJSON(content []byte) error {
	return json.Unmarshal(content, &[]any{&r.Index, &r.Cells})
}

type job struct {
	ID          string           `db:"id,key"`
	RecordType  string           `db:"record_type,fixed"`
	FileID      *string          `db:"file_id,fixed"`
	FileName    string           `db:"file_name,fixed"`
	Status      status           `db:"status"`
	Encoding    imports.Encoding `db:"encoding,fixed"`
	Delimiter   string           `db:"delimiter,fixed"`
	Headers     []string         `db:"headers,fixed"`
	Preview     []previewRow     `db:"preview,fixed"`
	RowCount    int              `db:"row_count"`
	Mapping     []*string        `db:"mapping"`
	Options     imports.Options  `db:"options"`
	Totals      imports.Totals   `db:"totals"`
	ErrorFileID *string          `db:"error_file_id"`
	RetryOf     *string          `db:"retry_of,fixed"`
	Failure     *string          `db:"failure_reason"`
	CreatedBy   string           `db:"created_by,fixed"`
	CreatedAt   clock.Moment     `db:"created_at,fixed"`
	UpdatedAt   clock.Moment     `db:"updated_at"`
	StartedAt   *clock.Moment    `db:"started_at"`
	FinishedAt  *clock.Moment    `db:"finished_at"`
	RedactedAt  *clock.Moment    `db:"privacy_redacted_at,fixed"`
}

func (j *job) ref() *change.Ref { return &change.Ref{Type: jobType, ID: j.ID} }

func (j *job) processed() int64 {
	return j.Totals.Imported + j.Totals.Updated + j.Totals.Skipped + j.Totals.Failed
}

func (j *job) updates() bool {
	return j.Options.DuplicateKey != imports.NoKey && j.Options.DuplicateStrategy == imports.Update
}

func (j *job) checksDuplicates() bool {
	return j.Options.DuplicateKey != imports.NoKey && j.Options.DuplicateStrategy != imports.Create
}

func (j *job) view(targets []target, keys []imports.DuplicateKey) *imports.Job {
	shown := &imports.Job{
		ID: j.ID, RecordType: j.RecordType, Status: string(j.Status), FileID: j.FileID, RedactedAt: j.RedactedAt, FileName: j.FileName,
		Encoding: j.Encoding, Delimiter: j.Delimiter, Headers: j.Headers, Preview: make([]imports.Row, len(j.Preview)), RowCount: j.RowCount,
		Mapping: j.Mapping, Options: j.Options, Totals: j.Totals, ErrorFileID: j.ErrorFileID, RetryOf: j.RetryOf, FailureReason: j.Failure,
		CreatedBy: j.CreatedBy, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt,
		Targets: make([]imports.Target, len(targets)), DuplicateKeys: append([]imports.DuplicateKey{}, keys...),
	}
	for index, row := range j.Preview {
		shown.Preview[index] = imports.Row(row)
	}
	for index := range targets {
		shown.Targets[index] = targets[index].Target
	}
	return shown
}

func missing() error { return fault.New(fault.NotFound, codeNotFound, "import was not found") }

func notEditable() error {
	return fault.New(fault.Conflict, codeNotEditable, "the import was already started and can no longer be changed")
}

func importable(ctx context.Context, kind string) (*record.Entity, error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled || !entity.Has(imports.Importable) {
		return nil, err
	}
	return entity, nil
}

func requireImportable(ctx context.Context, kind string) (*record.Entity, error) {
	entity, err := importable(ctx, kind)
	if err != nil {
		return nil, err
	}
	if entity == nil || entity.Create == "" {
		return nil, fault.New(fault.Validation, codeNotSupported, kind+" records cannot be imported")
	}
	return entity, access.Require(ctx, entity.Create)
}

type surroundings struct {
	set     *fields.Set
	targets []target
}

func surroundingsOf(ctx context.Context, kind string) (*surroundings, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return nil, err
	}
	targets, err := targetsOf(ctx, set)
	return &surroundings{set, targets}, err
}

func (s *surroundings) view(known *job) *imports.Job {
	return known.view(s.targets, keysOf(s.set.Entity))
}

func visible(ctx context.Context, written string) (*job, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missing()
	}
	known, err := findJob(ctx, id)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if known == nil || known.CreatedBy != scope.UserID && !scope.Has(access.SettingsManage) {
		return nil, missing()
	}
	return known, nil
}

func owned(ctx context.Context, written string) (*job, error) {
	known, err := visible(ctx, written)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if known.CreatedBy != scope.UserID {
		return nil, fault.New(fault.Forbidden, access.CodePermissionDenied, "only the user who created the import can change it")
	}
	return known, nil
}

func (s *surroundings) mappingOf(headers []string, previous *job) []*string {
	mapping := suggest(headers, s.targets)
	if previous == nil {
		return mapping
	}
	known := map[string]string{}
	for index, header := range previous.Headers {
		if index < len(previous.Mapping) && previous.Mapping[index] != nil {
			known[imports.NormalizeLabel(header)] = *previous.Mapping[index]
		}
	}
	used := map[string]bool{}
	for index, header := range headers {
		chosen := mapping[index]
		if key, mapped := known[imports.NormalizeLabel(header)]; mapped && find(s.targets, key) != nil {
			chosen = &key
		}
		if mapping[index] = nil; chosen != nil && !used[*chosen] {
			mapping[index], used[*chosen] = chosen, true
		}
	}
	return mapping
}

func create(ctx context.Context, sent *imports.Draft) (*imports.Job, error) {
	if _, err := requireImportable(ctx, sent.RecordType); err != nil {
		return nil, err
	}
	source, err := parse(sent.Content)
	if err != nil {
		return nil, err
	}
	known, err := surroundingsOf(ctx, sent.RecordType)
	if err != nil {
		return nil, err
	}
	var previous *job
	if retried := trimmed(sent.RetryOf); retried != nil {
		if previous, err = visible(ctx, *retried); err != nil {
			return nil, err
		}
		if previous.RecordType != sent.RecordType {
			return nil, fault.Field("invalid import", "retry_of", "must be an import of the same record type")
		}
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	file, err := files.Put(ctx, files.TidyName(sent.FileName), typeOf(sent.Content), sent.Content)
	if err != nil {
		return nil, err
	}
	at, count := file.CreatedAt, len(source.Rows)
	added := &job{
		ID: clock.NewID(), RecordType: sent.RecordType, FileID: &file.ID, FileName: file.Name, Status: draft, Encoding: source.Encoding,
		Delimiter: delimiterLabel(source.Delimiter), Headers: source.Headers, RowCount: count, Mapping: known.mappingOf(source.Headers, previous),
		Options: defaultOptions(known.set.Entity), Totals: imports.Totals{Total: int64(count), Pending: int64(count)},
		CreatedBy: scope.UserID, CreatedAt: at, UpdatedAt: at,
	}
	for _, row := range source.Rows[:min(count, previewRows)] {
		added.Preview = append(added.Preview, previewRow(row))
	}
	if previous != nil {
		added.RetryOf, added.Options = &previous.ID, previous.Options
	}
	if err := added.insert(ctx, file); err != nil {
		files.Discard(ctx, file)
		return nil, err
	}
	return known.view(added), nil
}

func delimiterLabel(delimiter byte) string {
	if delimiter == '\t' {
		return `\t`
	}
	return string(rune(delimiter))
}

func delimiterFrom(label string) byte {
	if label == `\t` {
		return '\t'
	}
	return label[0]
}

func trimmed(written *string) *string {
	if written == nil || strings.TrimSpace(*written) == "" {
		return nil
	}
	short := strings.TrimSpace(*written)
	return &short
}

func get(ctx context.Context, id string) (*imports.Job, error) {
	found, err := visible(ctx, id)
	if err != nil {
		return nil, err
	}
	known, err := surroundingsOf(ctx, found.RecordType)
	if err != nil {
		return nil, err
	}
	return known.view(found), nil
}
