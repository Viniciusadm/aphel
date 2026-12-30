package privacy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/privacy"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/payload"
	"aphel/records"
	"aphel/redaction"
)

const (
	runKind = "privacy.request.run"

	requestCreated    = "privacy_request.created"
	requestCancelled  = "privacy_request.cancelled"
	requestStarted    = "privacy_request.started"
	requestCompleted  = "privacy_request.completed"
	requestFailed     = "privacy_request.failed"
	requestDownloaded = "privacy_request.downloaded"
	exportExpired     = "privacy_request.export_expired"

	usualDays   = 15
	longestDays = 365
	mostTargets = 500
)

type status string

const (
	pending    status = "pending"
	processing status = "processing"
	completed  status = "completed"
	failed     status = "failed"
	cancelled  status = "cancelled"
)

type targets struct {
	records []change.Ref
	items   []contract.Target
}

type savedTargets struct {
	Records []shownRef        `json:"records"`
	Items   []contract.Target `json:"items"`
}

func (t *targets) count() int { return len(t.records) + len(t.items) }

func (t targets) MarshalJSON() ([]byte, error) {
	saved := savedTargets{Records: make([]shownRef, len(t.records)), Items: append([]contract.Target{}, t.items...)}
	for index, one := range t.records {
		saved.Records[index] = shownRef{one.Type, one.ID}
	}
	return json.Marshal(saved)
}

func (t *targets) UnmarshalJSON(content []byte) error {
	var saved savedTargets
	if err := json.Unmarshal(content, &saved); err != nil {
		return err
	}
	*t = targets{items: saved.Items}
	for _, one := range saved.Records {
		t.records = append(t.records, change.Ref{Type: one.RecordType, ID: one.ID})
	}
	return nil
}

type report struct {
	Records        int            `json:"records"`
	Attachments    int            `json:"attachments"`
	Files          int            `json:"files"`
	SourceItems    map[string]int `json:"source_items"`
	HistoryEntries int            `json:"history_entries"`
	ExternalItems  int            `json:"external_items"`
	Skipped        int            `json:"skipped"`
	Errors         int            `json:"errors"`
}

func newReport() *report { return &report{SourceItems: map[string]int{}} }

type stored struct {
	ID              string                `db:"id,key"`
	Kind            contract.Action       `db:"kind,fixed"`
	Status          status                `db:"status"`
	SubjectKind     redaction.SubjectKind `db:"subject_kind,fixed"`
	SubjectLabel    string                `db:"subject_label,fixed"`
	SubjectHash     string                `db:"subject_hash,fixed"`
	Targets         targets               `db:"targets,fixed"`
	DueAt           clock.Moment          `db:"due_at,fixed"`
	RequestedBy     *string               `db:"requested_by,fixed"`
	RequestedByName *string               `db:"requested_by_name" read:"(SELECT display_name FROM users WHERE users.id = privacy_requests.requested_by)"`
	ExecutedBy      *string               `db:"executed_by"`
	ExecutedByName  *string               `db:"executed_by_name" read:"(SELECT display_name FROM users WHERE users.id = privacy_requests.executed_by)"`
	Result          *report               `db:"result"`
	FailureReason   *string               `db:"failure_reason"`
	FileID          *string               `db:"file_id"`
	CreatedAt       clock.Moment          `db:"created_at,fixed"`
	UpdatedAt       clock.Moment          `db:"updated_at"`
	StartedAt       *clock.Moment         `db:"started_at"`
	FinishedAt      *clock.Moment         `db:"finished_at"`
}

type targetCounts struct {
	Records int `json:"records"`
	Items   int `json:"items"`
}

type shownRequest struct {
	ID            string                `json:"id"`
	Kind          contract.Action       `json:"kind"`
	Status        status                `json:"status"`
	SubjectKind   redaction.SubjectKind `json:"subject_kind"`
	SubjectLabel  string                `json:"subject_label"`
	DueAt         clock.Moment          `json:"due_at"`
	Overdue       bool                  `json:"overdue"`
	Targets       targetCounts          `json:"targets"`
	RequestedBy   *user                 `json:"requested_by"`
	ExecutedBy    *user                 `json:"executed_by"`
	Result        *report               `json:"result"`
	FailureReason *string               `json:"failure_reason"`
	Downloadable  bool                  `json:"download_available"`
	CreatedAt     clock.Moment          `json:"created_at"`
	StartedAt     *clock.Moment         `json:"started_at"`
	FinishedAt    *clock.Moment         `json:"finished_at"`
}

type shownTarget struct {
	RecordType string `json:"record_type"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Exists     bool   `json:"exists"`
}

type detailed struct {
	Request shownRequest      `json:"request"`
	Records []shownTarget     `json:"records"`
	Items   []contract.Target `json:"items"`
	Sources []shownSource     `json:"sources"`
}

type sentRef struct {
	RecordType string `json:"record_type"`
	ID         string `json:"id"`
}

type sentTargets struct {
	Records []sentRef         `json:"records,default"`
	Items   []contract.Target `json:"items,default"`
}

type creation struct {
	Kind    string      `json:"kind"`
	Term    string      `json:"term"`
	Targets sentTargets `json:"targets,default"`
	DueAt   *string     `json:"due_at"`
}

func missingRequest() error {
	return fault.New(fault.NotFound, codeRequestNotFound, "privacy request was not found")
}

func (s *stored) ref() *change.Ref { return &change.Ref{Type: requestType, ID: s.ID} }

func (s *stored) shown() *shownRequest {
	open := s.Status == pending || s.Status == processing
	return &shownRequest{
		ID: s.ID, Kind: s.Kind, Status: s.Status, SubjectKind: s.SubjectKind, SubjectLabel: s.SubjectLabel,
		DueAt: s.DueAt, Overdue: open && s.DueAt.Before(clock.Now()), Targets: targetCounts{len(s.Targets.records), len(s.Targets.items)},
		RequestedBy: userOf(s.RequestedBy, s.RequestedByName), ExecutedBy: userOf(s.ExecutedBy, s.ExecutedByName),
		Result: s.Result, FailureReason: s.FailureReason, Downloadable: s.FileID != nil && s.Status == completed,
		CreatedAt: s.CreatedAt, StartedAt: s.StartedAt, FinishedAt: s.FinishedAt,
	}
}

func (c *creation) wanted() (*targets, *time.Time, error) {
	invalid := func(name, problem string) error { return fault.Field("invalid privacy request", name, problem) }
	wanted := &targets{items: c.Targets.Items}
	for _, sent := range c.Targets.Records {
		subject, err := files.ParseRecord(strings.TrimSpace(sent.RecordType), strings.TrimSpace(sent.ID))
		if err != nil {
			return nil, nil, invalid("targets.records", "must reference valid records")
		}
		wanted.records = append(wanted.records, subject)
	}
	written := httpapi.Trimmed(c.DueAt)
	if written == "" {
		return wanted, nil, nil
	}
	due, problem := payload.ParseMoment(written)
	if problem != "" {
		return nil, nil, invalid("due_at", "must be an RFC 3339 date-time")
	}
	return wanted, &due, nil
}

func (t *targets) check(ctx context.Context, due, now time.Time) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	var problems fault.Problems
	for _, one := range t.records {
		if !personal(registry.Find(one.Type)) {
			problems.Check("targets.records", "only record types that keep personal data and can be deleted are supported")
			break
		}
	}
	if t.count() > mostTargets {
		problems.Check("targets", fmt.Sprintf("at most %d items per request", mostTargets))
	}
	if due.Before(now.AddDate(0, 0, -1)) || due.After(now.AddDate(0, 0, longestDays)) {
		problems.Check("due_at", fmt.Sprintf("must be within the next %d days", longestDays))
	}
	return problems.Failure("invalid privacy request")
}

func (c *creation) kind() (contract.Action, error) {
	kind := contract.Action(strings.TrimSpace(c.Kind))
	switch kind {
	case contract.Export, contract.Anonymize, contract.Delete:
		return kind, nil
	}
	return "", fault.Field("invalid privacy data", "kind", "must be export, anonymize or delete")
}

func create(ctx context.Context, sent *creation) (*shownRequest, error) {
	wanted, sentDue, err := sent.wanted()
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(access.PrivacyManage); err != nil {
		return nil, err
	}
	kind, err := sent.kind()
	if err != nil {
		return nil, err
	}
	subject, err := parseSubject(sent.Term)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	due := now.AddDate(0, 0, usualDays)
	if sentDue != nil {
		due = *sentDue
	}
	if err := wanted.check(ctx, due, now); err != nil {
		return nil, err
	}
	if wanted, err = wanted.confirmed(ctx); err != nil {
		return nil, err
	}
	if wanted.count() > mostTargets {
		return nil, fault.Newf(fault.Validation, "", "at most %d items per request", mostTargets)
	}
	if err := wanted.keepExisting(ctx); err != nil {
		return nil, err
	}
	if wanted.count() == 0 {
		return nil, fault.New(fault.Validation, codeNoTargets, "select at least one existing record or source item")
	}
	added := &stored{
		ID: clock.NewID(), Kind: kind, Status: pending, SubjectKind: subject.Kind, SubjectLabel: subject.Label(), SubjectHash: subject.Hash(), Targets: *wanted,
		DueAt: clock.Moment{Time: due}, RequestedBy: &scope.UserID, CreatedAt: clock.Moment{Time: now}, UpdatedAt: clock.Moment{Time: now},
	}
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := requests.Insert(ctx, tx, added); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: added.ref(), Type: requestCreated,
			Payload: map[string]any{"request_id": added.ID, "kind": kind, "subject_kind": subject.Kind, "due_at": clock.Offset(due), "targets": wanted.count()},
			Changes: []change.Field{
				{Field: "kind", New: kind}, {Field: "subject_label", New: added.SubjectLabel}, {Field: "targets", New: wanted}, {Field: "due_at", New: clock.Offset(due)},
			},
		})
	})
	if err != nil {
		return nil, err
	}
	return reloaded(ctx, added.ID)
}

func reloaded(ctx context.Context, id string) (*shownRequest, error) {
	found, err := find(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, missingRequest()
	}
	return found.shown(), nil
}

func load(ctx context.Context, written string) (*stored, error) {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missingRequest()
	}
	found, err := find(ctx, id)
	if err == nil && found == nil {
		err = missingRequest()
	}
	return found, err
}

func get(ctx context.Context, id string) (*detailed, error) {
	found, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	shown := &detailed{Request: *found.shown(), Records: make([]shownTarget, len(found.Targets.records)), Items: append([]contract.Target{}, found.Targets.items...)}
	for index, one := range found.Targets.records {
		shown.Records[index] = shownTarget{RecordType: one.Type, ID: one.ID}
		entity := registry.Find(one.Type)
		if !personal(entity) {
			continue
		}
		inspected, err := records.Inspect(ctx, entity, one.ID)
		if err != nil {
			return nil, err
		}
		if inspected != nil {
			shown.Records[index].Title, shown.Records[index].Exists = titleOf(entity, inspected), true
		}
	}
	shown.Sources, err = shownSources(ctx)
	return shown, err
}

func notPending() error {
	return fault.New(fault.Conflict, codeNotPending, "only pending requests can be cancelled or executed")
}

func (s *stored) move(ctx context.Context, tx *database.Tx, to status, event string, sent map[string]any, more ...change.Field) error {
	from := s.Status
	s.Status = to
	saved, err := s.save(ctx, tx, from)
	if err != nil {
		return err
	}
	if !saved {
		return notPending()
	}
	sent["request_id"], sent["kind"] = s.ID, s.Kind
	return change.Record(ctx, tx, change.Mutation{
		Record: s.ref(), Type: event, Payload: sent, Changes: append([]change.Field{{Field: "status", Old: from, New: to}}, more...),
	})
}

func cancel(ctx context.Context, id string) (*shownRequest, error) {
	found, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	if found.Status != pending {
		return nil, notPending()
	}
	now := clock.Moment{Time: clock.Now()}
	found.UpdatedAt, found.FinishedAt = now, &now
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return found.move(ctx, tx, cancelled, requestCancelled, map[string]any{})
	})
	if err != nil {
		return nil, err
	}
	return reloaded(ctx, found.ID)
}

func execute(ctx context.Context, id string) (*shownRequest, error) {
	found, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	if found.Status != pending {
		return nil, notPending()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Moment{Time: clock.Now()}
	found.ExecutedBy, found.StartedAt, found.UpdatedAt = &scope.UserID, &now, now
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := found.move(ctx, tx, processing, requestStarted, map[string]any{"requested_by": scope.UserID}); err != nil {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: runKind, Payload: runJob{found.ID, scope.UserID}, MaxAttempts: 3, UniqueKey: "privacy_request:" + found.ID})
		return err
	})
	if err != nil {
		return nil, err
	}
	return reloaded(ctx, found.ID)
}

func download(ctx context.Context, id string) (*files.File, io.ReadCloser, error) {
	found, err := load(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	unavailable := fault.New(fault.NotFound, codeUnavailable, "the export file of this request is not available")
	if found.Kind != contract.Export || found.Status != completed || found.FileID == nil {
		return nil, nil, unavailable
	}
	file, err := files.Find(ctx, *found.FileID)
	if err != nil {
		if fault.From(err).Kind == fault.NotFound {
			err = unavailable
		}
		return nil, nil, err
	}
	content, err := file.Open(ctx)
	if err != nil {
		return nil, nil, err
	}
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return change.Audit(ctx, tx, change.Mutation{Record: found.ref(), Type: requestDownloaded, Changes: []change.Field{{Field: "file_id", New: file.ID}}})
	})
	if err != nil {
		content.Close()
		return nil, nil, err
	}
	return file, content, nil
}
