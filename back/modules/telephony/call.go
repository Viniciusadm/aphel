package telephony

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/tasks"
	"aphel/contracts/telephony"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
	"aphel/transcription"
)

const (
	codeCallNotFound = "call_not_found"
	codeTypeMissing  = "call_activity_type_missing"

	callTypeKey     = "call"
	longestCall     = 86_400
	longestURL      = 2048
	longestPhone    = 64
	longestProvider = 128
	longestCallID   = 255

	recordingField = "recording_url"
	fileField      = "recording_file_id"
	providerField  = "provider"
	callIDField    = "provider_call_id"
	phoneField     = "phone_number"
	outcomeField   = "outcome_key"
)

type direction string

const outbound direction = "outbound"

func (direction) Choices() []string { return []string{"inbound", string(outbound)} }

type details struct {
	Direction    direction `json:"direction"`
	OutcomeKey   string    `json:"outcome_key"`
	Duration     *int64    `json:"duration_seconds"`
	Phone        *string   `json:"phone_number"`
	RecordingURL *string   `json:"recording_url"`
	FileID       *string   `json:"recording_file_id"`
	Provider     *string   `json:"provider"`
	CallID       *string   `json:"provider_call_id"`
	SessionID    *string   `json:"-"`
}

type call struct {
	details
	id               string
	outcomeName      *string
	connected        bool
	transcript       *string
	transcriptStatus *string
	transcribedAt    *time.Time
	updatedAt        time.Time
}

type outcomeSummary struct {
	Key       string  `json:"key"`
	Name      *string `json:"name"`
	Connected bool    `json:"is_connected"`
}

type callView struct {
	Direction        direction      `json:"direction"`
	Outcome          outcomeSummary `json:"outcome"`
	Duration         *int64         `json:"duration_seconds"`
	Phone            *string        `json:"phone_number"`
	RecordingURL     *string        `json:"recording_url"`
	Provider         *string        `json:"provider"`
	CallID           *string        `json:"provider_call_id"`
	SessionID        *string        `json:"session_id"`
	HasRecording     bool           `json:"has_recording"`
	FileID           *string        `json:"recording_file_id"`
	Transcript       *string        `json:"transcript"`
	TranscriptStatus *string        `json:"transcript_status"`
	TranscribedAt    *string        `json:"transcribed_at"`
	UpdatedAt        string         `json:"updated_at"`
}

type logRequest struct {
	_            payload.Strict
	RecordType   *string       `json:"record_type"`
	RecordID     *string       `json:"record_id"`
	Direction    *direction    `json:"direction"`
	OutcomeKey   string        `json:"outcome_key"`
	Duration     *int64        `json:"duration_seconds"`
	Phone        *string       `json:"phone_number"`
	RecordingURL *string       `json:"recording_url"`
	FileID       *string       `json:"recording_file_id"`
	Title        *string       `json:"title"`
	Notes        *string       `json:"notes"`
	OccurredAt   *string       `json:"occurred_at"`
	Provider     *string       `json:"provider"`
	CallID       *string       `json:"provider_call_id"`
	Custom       record.Values `json:"custom_fields,default"`
}

type updateRequest struct {
	_            payload.Strict
	Direction    *direction               `json:"direction"`
	OutcomeKey   *string                  `json:"outcome_key"`
	Duration     payload.Optional[int64]  `json:"duration_seconds"`
	Phone        payload.Optional[string] `json:"phone_number"`
	RecordingURL payload.Optional[string] `json:"recording_url"`
	FileID       payload.Optional[string] `json:"recording_file_id"`
}

type prepared struct {
	details
	outcome *outcome
	draft   tasks.Draft
	id      string
}

func callMissing() error { return fault.New(fault.NotFound, codeCallNotFound, "call was not found") }

func (c *call) view() *callView {
	return &callView{
		Direction: c.Direction, Outcome: outcomeSummary{c.OutcomeKey, c.outcomeName, c.connected}, Duration: c.Duration, Phone: c.Phone,
		RecordingURL: c.RecordingURL, Provider: c.Provider, CallID: c.CallID, SessionID: c.SessionID,
		HasRecording: c.RecordingURL != nil || c.FileID != nil || c.CallID != nil, FileID: c.FileID,
		Transcript: c.transcript, TranscriptStatus: c.transcriptStatus, TranscribedAt: clock.OptionalText(c.transcribedAt), UpdatedAt: clock.Text(c.updatedAt),
	}
}

func attachCalls(ctx context.Context, _ *record.Entity, items []record.Values) error {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if id, ok := item["id"].(string); ok {
			ids = append(ids, id)
		}
	}
	found, err := findCalls(ctx, ids)
	if err != nil {
		return err
	}
	views := make(map[string]*callView, len(found))
	for index := range found {
		views[found[index].id] = found[index].view()
	}
	for _, item := range items {
		id, _ := item["id"].(string)
		if item["call"] = nil; views[id] != nil {
			item["call"] = views[id]
		}
	}
	return nil
}

func tidied(written *string, name string, longest int, problems *fault.Problems) *string {
	if written == nil {
		return nil
	}
	value := strings.TrimSpace(*written)
	switch {
	case value == "":
		return nil
	case utf8.RuneCountInString(value) > longest:
		problems.Check(name, "must have at most "+strconv.Itoa(longest)+" characters")
		return nil
	}
	return &value
}

func tidyDuration(written *int64, problems *fault.Problems) *int64 {
	if written != nil && (*written < 0 || *written > longestCall) {
		problems.Check("duration_seconds", "must be between 0 and "+strconv.Itoa(longestCall))
		return nil
	}
	return written
}

func tidyRecording(written *string, problems *fault.Problems) *string {
	address := tidied(written, recordingField, longestURL, problems)
	if address != nil && !strings.HasPrefix(*address, "https://") && !strings.HasPrefix(*address, "http://") {
		problems.Check(recordingField, "must be an http or https address")
		return nil
	}
	return address
}

func tidyFile(ctx context.Context, written *string, problems *fault.Problems) (*string, error) {
	if written == nil || strings.TrimSpace(*written) == "" {
		return nil, nil
	}
	id, valid := clock.ParseID(*written)
	if !valid {
		problems.Check(fileField, "must be a file id")
		return nil, nil
	}
	file, err := files.Find(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case file == nil:
		problems.Check(fileField, "the file does not exist")
		return nil, nil
	case !transcription.Audible(file.Type):
		problems.Check(fileField, "must be an audio file")
		return nil, nil
	}
	return &id, nil
}

func (p *prepared) identify(ctx context.Context, request *logRequest, problems *fault.Problems) error {
	p.Provider = tidied(request.Provider, providerField, longestProvider, problems)
	p.CallID = tidied(request.CallID, callIDField, longestCallID, problems)
	switch {
	case (p.Provider == nil) != (p.CallID == nil):
		problems.Check(callIDField, "provider and provider_call_id must be sent together")
	case p.Provider != nil:
		known, err := callOfProvider(ctx, *p.Provider, *p.CallID)
		if err != nil {
			return err
		}
		if known != "" {
			problems.Check(callIDField, "this call was already logged")
		}
	}
	return nil
}

func prepare(ctx context.Context, request *logRequest, sessionID *string, infer bool) (*prepared, error) {
	if err := access.Require(ctx, crm.CreateTasks); err != nil {
		return nil, err
	}
	var problems fault.Problems
	made := &prepared{details: details{Direction: outbound, SessionID: sessionID}}
	if request.Direction != nil {
		made.Direction = *request.Direction
	}
	made.Duration = tidyDuration(request.Duration, &problems)
	var err error
	if made.outcome, err = resolveOutcome(ctx, request.OutcomeKey, made.Duration, infer, &problems); err != nil {
		return nil, err
	}
	made.Phone = tidied(request.Phone, phoneField, longestPhone, &problems)
	made.RecordingURL = tidyRecording(request.RecordingURL, &problems)
	if made.FileID, err = tidyFile(ctx, request.FileID, &problems); err != nil {
		return nil, err
	}
	if err := made.identify(ctx, request, &problems); err != nil {
		return nil, err
	}
	if request.OccurredAt != nil {
		if _, problem := payload.ParseMoment(strings.TrimSpace(*request.OccurredAt)); problem != "" {
			problems.Check("occurred_at", "must be an RFC 3339 instant")
		}
	}
	if err := problems.Failure("invalid call"); err != nil {
		return nil, err
	}
	made.OutcomeKey = made.outcome.Key
	return made, made.describe(ctx, request)
}

func (p *prepared) describe(ctx context.Context, request *logRequest) error {
	transactions, err := tasks.FindTransactions(ctx)
	if err != nil {
		return err
	}
	kind, err := transactions.TypeForCreation(ctx, callTypeKey)
	if err == nil && kind == nil {
		err = fault.New(fault.Validation, codeTypeMissing, "the organization has no call activity type")
	}
	if err != nil {
		return err
	}
	title := kind.Name + " · " + p.outcome.Name
	if request.Title != nil && strings.TrimSpace(*request.Title) != "" {
		title = strings.TrimSpace(*request.Title)
	}
	p.draft = tasks.Draft{
		NewTask:     tasks.NewTask{Title: title, TypeID: kind.ID, RecordType: request.RecordType, RecordID: request.RecordID, Description: request.Notes},
		CompletedAt: request.OccurredAt, Custom: request.Custom,
	}
	if p.Duration != nil && *p.Duration > 0 {
		minutes := (*p.Duration + 59) / 60
		p.draft.DurationMinutes = &minutes
	}
	return nil
}

func (p *prepared) record() *change.Ref {
	if p.draft.RecordType == nil || p.draft.RecordID == nil {
		return nil
	}
	id, _ := clock.ParseID(*p.draft.RecordID)
	return &change.Ref{Type: strings.TrimSpace(*p.draft.RecordType), ID: id}
}

func (p *prepared) insert(ctx context.Context, tx *database.Tx) error {
	transactions, err := tasks.FindTransactions(ctx)
	if err != nil {
		return err
	}
	if p.id, err = transactions.CreateCompleted(ctx, tx, &p.draft); err != nil {
		return err
	}
	if err := insertCall(ctx, tx, p.id, &p.details, clock.Now()); err != nil {
		return err
	}
	if err := scheduleTranscription(ctx, tx, p.id, nil, p.FileID); err != nil {
		return err
	}
	changes, err := change.Between(nil, p.details)
	if err != nil {
		return err
	}
	return (&announcement{p.id, &p.details, p.outcome, p.record(), changes}).publish(ctx, tx, telephony.CallLogged)
}

func transact(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func shownTask(ctx context.Context, id string) (record.Values, error) {
	transactions, err := tasks.FindTransactions(ctx)
	if err != nil {
		return nil, err
	}
	return transactions.Show(ctx, id)
}

func logCall(ctx context.Context, request *logRequest, infer bool) (record.Values, error) {
	made, err := prepare(ctx, request, nil, infer)
	if err != nil {
		return nil, err
	}
	if err := transact(ctx, func(ctx context.Context, tx *database.Tx) error { return made.insert(ctx, tx) }); err != nil {
		return nil, err
	}
	return shownTask(ctx, made.id)
}

type announcement struct {
	taskID  string
	made    *details
	outcome *outcome
	record  *change.Ref
	changes []change.Field
}

func (a *announcement) publish(ctx context.Context, tx *database.Tx, event string) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	about := map[string]any{
		"activity_id": a.taskID, "activity_type_key": callTypeKey, "direction": a.made.Direction, "outcome_key": a.outcome.Key, "outcome_name": a.outcome.Name,
		"is_connected": a.outcome.Connected, "duration_seconds": a.made.Duration, "has_recording": a.made.RecordingURL != nil || a.made.FileID != nil,
		"provider": a.made.Provider, "provider_call_id": a.made.CallID, "session_id": a.made.SessionID, "user_id": scope.UserID,
		"record_type": nil, "record_id": nil, "records": []any{}, "occurred_at": clock.Text(clock.Now()),
	}
	if a.record != nil {
		about["record_type"], about["record_id"] = a.record.Type, a.record.ID
		about["records"] = []any{map[string]any{"record_type": a.record.Type, "record_id": a.record.ID}}
	}
	if event == telephony.CallUpdated {
		about["changes"] = a.changes
	}
	return change.Record(ctx, tx, change.Mutation{Record: &change.Ref{Type: tasks.Record, ID: a.taskID}, Type: event, Payload: about, Changes: a.changes})
}

func (r *updateRequest) onto(ctx context.Context, current *details) (*details, *outcome, error) {
	var problems fault.Problems
	var chosen *outcome
	updated := *current
	if r.Direction != nil {
		updated.Direction = *r.Direction
	}
	if r.OutcomeKey != nil {
		var err error
		if chosen, err = resolveOutcome(ctx, *r.OutcomeKey, nil, false, &problems); err != nil {
			return nil, nil, err
		}
		if chosen != nil {
			updated.OutcomeKey = chosen.Key
		}
	}
	if r.Duration.Set {
		updated.Duration = tidyDuration(r.Duration.Value, &problems)
	}
	if r.Phone.Set {
		updated.Phone = tidied(r.Phone.Value, phoneField, longestPhone, &problems)
	}
	if r.RecordingURL.Set {
		updated.RecordingURL = tidyRecording(r.RecordingURL.Value, &problems)
	}
	if r.FileID.Set {
		var err error
		if updated.FileID, err = tidyFile(ctx, r.FileID.Value, &problems); err != nil {
			return nil, nil, err
		}
	}
	return &updated, chosen, problems.Failure("invalid call")
}

func editable(ctx context.Context, written string) (*call, *change.Ref, error) {
	if err := access.Require(ctx, crm.UpdateTasks); err != nil {
		return nil, nil, err
	}
	transactions, err := tasks.FindTransactions(ctx)
	if err != nil {
		return nil, nil, err
	}
	linked, err := transactions.Linked(ctx, written)
	if err != nil {
		return nil, nil, err
	}
	subject, err := records.Accessible(ctx, tasks.Record, written, records.Updating)
	if fault.Is(err, records.CodeNotFound) {
		err = fault.New(fault.Forbidden, access.CodePermissionDenied, "missing permission to update this activity")
	}
	if err != nil {
		return nil, nil, err
	}
	current, err := findCall(ctx, subject.ID)
	if err == nil && current == nil {
		err = callMissing()
	}
	return current, linked, err
}

func revise(ctx context.Context, written string, request *updateRequest, expected *time.Time) (record.Values, error) {
	current, linked, err := editable(ctx, written)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.updatedAt); err != nil {
		return nil, err
	}
	updated, chosen, err := request.onto(ctx, &current.details)
	if err != nil {
		return nil, err
	}
	changes, err := change.Between(current.details, updated)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return shownTask(ctx, current.id)
	}
	if chosen == nil {
		if chosen, err = outcomeByKey(ctx, updated.OutcomeKey); err == nil && chosen == nil {
			err = callMissing()
		}
		if err != nil {
			return nil, err
		}
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := updateCall(ctx, tx, current.id, updated, clock.Now()); err != nil {
			return err
		}
		if err := scheduleTranscription(ctx, tx, current.id, current.FileID, updated.FileID); err != nil {
			return err
		}
		return (&announcement{current.id, updated, chosen, linked, changes}).publish(ctx, tx, telephony.CallUpdated)
	})
	if err != nil {
		return nil, err
	}
	return shownTask(ctx, current.id)
}
