package telephony

import (
	"context"
	"strconv"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/people"
	"aphel/contracts/views"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	sessionKind          = "telephony.call_session"
	eventStarted         = "call_session.started"
	eventCompleted       = "call_session.completed"
	codeSessionMissing   = "call_session_not_found"
	codeViewMissing      = "call_session_view_not_found"
	codeSessionEmpty     = "call_session_empty"
	codeSessionCompleted = "call_session_completed"
	codeItemMissing      = "call_session_item_not_found"

	mostContacts  = 500
	longestName   = 200
	longestScript = 20_000
	scriptSetting = "call_script"

	active      = "active"
	completed   = "completed"
	itemPending = "pending"
	itemLogged  = "logged"
	itemSkipped = "skipped"
)

type session struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	ViewID      *string       `json:"view_id"`
	Script      *string       `json:"script"`
	Status      string        `json:"status"`
	Position    uint32        `json:"position"`
	Total       uint32        `json:"total"`
	Counts      *counts       `json:"counts"`
	Current     *sessionItem  `json:"current"`
	CompletedAt *clock.Moment `json:"completed_at"`
	CreatedAt   clock.Moment  `json:"created_at"`
	UpdatedAt   clock.Moment  `json:"updated_at"`
	userID      string
}

type counts struct {
	Pending uint32 `json:"pending"`
	Logged  uint32 `json:"logged"`
	Skipped uint32 `json:"skipped"`
}

type sessionItem struct {
	Position    uint32        `json:"position"`
	ContactID   string        `json:"contact_id"`
	ContactName *string       `json:"contact_name"`
	Status      string        `json:"status"`
	ActivityID  *string       `json:"activity_id"`
	OutcomeKey  *string       `json:"outcome_key"`
	HandledAt   *clock.Moment `json:"handled_at"`
}

type startSessionRequest struct {
	_      payload.Strict
	ViewID string  `json:"view_id"`
	Name   *string `json:"name"`
	Script *string `json:"script"`
}

type sessionCallRequest struct {
	_            payload.Strict
	Position     *uint32       `json:"position"`
	Direction    *direction    `json:"direction"`
	OutcomeKey   string        `json:"outcome_key"`
	Duration     *int64        `json:"duration_seconds"`
	Phone        *string       `json:"phone_number"`
	RecordingURL *string       `json:"recording_url"`
	Notes        *string       `json:"notes"`
	Provider     *string       `json:"provider"`
	CallID       *string       `json:"provider_call_id"`
	Custom       record.Values `json:"custom_fields,default"`
}

type positionRequest struct {
	_        payload.Strict
	Position *uint32 `json:"position"`
}

type cursorRequest struct {
	_        payload.Strict
	Position uint32 `json:"position"`
}

type sessionCall struct {
	Activity record.Values `json:"activity"`
	Session  *session      `json:"session"`
}

func sessionMissing() error {
	return fault.New(fault.NotFound, codeSessionMissing, "call session was not found")
}

func alreadyCompleted() error {
	return fault.New(fault.Conflict, codeSessionCompleted, "the call session is already completed")
}

func peopleView(ctx context.Context, written string) (*views.Snapshot, error) {
	id, valid := clock.ParseID(written)
	if valid {
		view, err := views.Visible(ctx, id)
		if err != nil || view != nil && view.RecordType == people.Record {
			return view, err
		}
	}
	return nil, fault.New(fault.NotFound, codeViewMissing, "saved view of people was not found")
}

func startSession(ctx context.Context, request startSessionRequest) (*session, error) {
	if err := access.Require(ctx, crm.CreateTasks); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	view, err := peopleView(ctx, request.ViewID)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	now := clock.Moment{Time: clock.Now()}
	started := &session{ID: clock.NewID(), ViewID: &view.ID, Name: text.Cut(view.Name, longestName), Status: active, CreatedAt: now, UpdatedAt: now, userID: scope.UserID}
	if name := tidied(request.Name, "name", longestName, &problems); name != nil {
		started.Name = *name
	}
	script := request.Script
	if written, ok := view.Settings[scriptSetting].(string); ok && script == nil {
		script = &written
	}
	started.Script = tidied(script, "script", longestScript, &problems)
	if err := problems.Failure("invalid call session"); err != nil {
		return nil, err
	}
	contacts, matched, err := contactsOf(ctx, view)
	if err != nil {
		return nil, err
	}
	started.Total = uint32(len(contacts))
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := insertSession(ctx, tx, started, contacts); err != nil {
			return err
		}
		return started.announce(ctx, tx, eventStarted, map[string]any{"matched": matched})
	})
	if err != nil {
		return nil, err
	}
	return started, started.complement(ctx)
}

func contactsOf(ctx context.Context, view *views.Snapshot) (ids []string, matched int, err error) {
	entity, enabled, err := module.EnabledEntity(ctx, people.Record)
	if err != nil {
		return nil, 0, err
	}
	if enabled {
		ids, matched, err = query.List(ctx, entity, &query.Query{Filter: view.Filter, Sort: view.Sort, Limit: mostContacts})
	}
	if err == nil && len(ids) == 0 {
		err = fault.New(fault.Validation, codeSessionEmpty, "the view has no people to call")
	}
	return ids, matched, err
}

func (s *session) announce(ctx context.Context, tx *database.Tx, event string, extra map[string]any) error {
	about := map[string]any{"session_id": s.ID, "name": s.Name, "view_id": s.ViewID, "user_id": s.userID, "status": s.Status, "total": s.Total}
	for name, value := range extra {
		about[name] = value
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: sessionKind, ID: s.ID}, Type: event, Payload: about, Changes: []change.Field{{Field: "status", New: s.Status}},
	})
}

func (s *session) complement(ctx context.Context) (err error) {
	if s.Counts, err = countItems(ctx, s.ID); err != nil || s.Position >= s.Total {
		return err
	}
	if s.Current, err = itemAt(ctx, s.ID, s.Position); err != nil || s.Current == nil {
		return err
	}
	return nameContacts(ctx, s.Current)
}

func nameContacts(ctx context.Context, items ...*sessionItem) error {
	ids := make([]string, len(items))
	for index, item := range items {
		ids[index] = item.ContactID
	}
	labels, err := records.Labels(ctx, people.Record, ids)
	for _, item := range items {
		item.ContactName = labels[item.ContactID].Title
	}
	return err
}

func ownSession(ctx context.Context, need access.Permission, written string) (*session, error) {
	if err := access.Require(ctx, need); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, sessionMissing()
	}
	found, err := findSession(ctx, id)
	if err == nil && (found == nil || found.userID != scope.UserID) {
		err = sessionMissing()
	}
	return found, err
}

func activeSession(ctx context.Context, written string) (*session, error) {
	found, err := ownSession(ctx, crm.CreateTasks, written)
	if err == nil && found.Status != active {
		err = alreadyCompleted()
	}
	return found, err
}

func listSessions(ctx context.Context, activeOnly bool, page httpapi.Page) (int, []session, error) {
	if err := access.Require(ctx, crm.ReadTasks); err != nil {
		return 0, nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return 0, nil, err
	}
	return sessionsOf(ctx, scope.UserID, activeOnly, page.Offset(), page.Size)
}

func getSession(ctx context.Context, written string) (*session, error) {
	found, err := ownSession(ctx, crm.ReadTasks, written)
	if err != nil {
		return nil, err
	}
	return found, found.complement(ctx)
}

func listItems(ctx context.Context, written string, page httpapi.Page) (int, []sessionItem, error) {
	owner, err := ownSession(ctx, crm.ReadTasks, written)
	if err != nil {
		return 0, nil, err
	}
	total, found, err := itemsOf(ctx, owner.ID, page.Offset(), page.Size)
	if err != nil || len(found) == 0 {
		return total, found, err
	}
	shown := make([]*sessionItem, len(found))
	for index := range found {
		shown[index] = &found[index]
	}
	return total, found, nameContacts(ctx, shown...)
}

func (s *session) at(ctx context.Context, wanted *uint32) (*sessionItem, error) {
	position := s.Position
	if wanted != nil {
		position = *wanted
	}
	item, err := itemAt(ctx, s.ID, position)
	if err == nil && item == nil {
		err = fault.New(fault.NotFound, codeItemMissing, "the call session has no contact at this position")
	}
	return item, err
}

func (s *session) locked(ctx context.Context, work func(*database.Tx, *session) error) (*session, error) {
	var current *session
	err := transact(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		if current, err = lockSession(ctx, tx, s.ID); err != nil {
			return err
		}
		switch {
		case current == nil:
			return sessionMissing()
		case current.Status != active:
			return alreadyCompleted()
		}
		return work(tx, current)
	})
	if err != nil {
		return nil, err
	}
	return current, current.complement(ctx)
}

func (s *session) advance(ctx context.Context, tx *database.Tx, after uint32) error {
	next, found, err := nextPending(ctx, tx, s.ID, after)
	if err != nil {
		return err
	}
	if !found {
		return s.finish(ctx, tx)
	}
	return s.move(ctx, tx, next)
}

func (s *session) move(ctx context.Context, tx *database.Tx, position uint32) error {
	s.Position, s.UpdatedAt.Time = position, clock.Now()
	return saveSession(ctx, tx, s)
}

func (s *session) finish(ctx context.Context, tx *database.Tx) error {
	now := clock.Moment{Time: clock.Now()}
	s.Status, s.Position, s.CompletedAt, s.UpdatedAt = completed, s.Total, &now, now
	if err := saveSession(ctx, tx, s); err != nil {
		return err
	}
	return s.announce(ctx, tx, eventCompleted, nil)
}

func logInSession(ctx context.Context, written string, request sessionCallRequest) (*sessionCall, error) {
	found, err := activeSession(ctx, written)
	if err != nil {
		return nil, err
	}
	item, err := found.at(ctx, request.Position)
	if err != nil {
		return nil, err
	}
	kind := people.Record
	made, err := prepare(ctx, &logRequest{
		RecordType: &kind, RecordID: &item.ContactID, Direction: request.Direction, OutcomeKey: request.OutcomeKey, Duration: request.Duration, Phone: request.Phone,
		RecordingURL: request.RecordingURL, Notes: request.Notes, Provider: request.Provider, CallID: request.CallID, Custom: request.Custom,
	}, &found.ID, false)
	if err != nil {
		return nil, err
	}
	updated, err := found.locked(ctx, func(tx *database.Tx, current *session) error {
		if err := made.insert(ctx, tx); err != nil {
			return err
		}
		item.Status, item.ActivityID, item.OutcomeKey = itemLogged, &made.id, &made.OutcomeKey
		if err := markItem(ctx, tx, current.ID, item, clock.Now()); err != nil {
			return err
		}
		return current.advance(ctx, tx, item.Position)
	})
	if err != nil {
		return nil, err
	}
	task, err := shownTask(ctx, made.id)
	return &sessionCall{task, updated}, err
}

func skipInSession(ctx context.Context, written string, request positionRequest) (*session, error) {
	found, err := activeSession(ctx, written)
	if err != nil {
		return nil, err
	}
	item, err := found.at(ctx, request.Position)
	if err != nil {
		return nil, err
	}
	return found.locked(ctx, func(tx *database.Tx, current *session) error {
		if item.Status == itemPending {
			if err := markItem(ctx, tx, current.ID, &sessionItem{Position: item.Position, Status: itemSkipped}, clock.Now()); err != nil {
				return err
			}
		}
		return current.advance(ctx, tx, item.Position)
	})
}

func moveSession(ctx context.Context, written string, request cursorRequest) (*session, error) {
	found, err := activeSession(ctx, written)
	if err != nil {
		return nil, err
	}
	if request.Position >= found.Total {
		return nil, fault.Field("invalid position", "position", "must be between 0 and "+strconv.Itoa(int(max(found.Total, 1)-1)))
	}
	return found.locked(ctx, func(tx *database.Tx, current *session) error {
		if current.Position == request.Position {
			return nil
		}
		return current.move(ctx, tx, request.Position)
	})
}

func finishSession(ctx context.Context, written string) (*session, error) {
	found, err := activeSession(ctx, written)
	if err != nil {
		return nil, err
	}
	return found.locked(ctx, func(tx *database.Tx, current *session) error { return current.finish(ctx, tx) })
}
