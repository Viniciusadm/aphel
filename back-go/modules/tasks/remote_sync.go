package tasks

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/remote_calendar"
	"aphel/contracts/tasks"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/oauth"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/secrets"
	"aphel/tenant"
	"aphel/text"
)

const (
	syncedPast         = 30 * 24 * time.Hour
	syncedFuture       = 90 * 24 * time.Hour
	mostEvents         = 5000
	mostAttendees      = 20
	usualMeeting       = 30
	longestRemoteTitle = 255
	longestRemoteText  = 5000
	longestRemoteID    = 255
)

func failureCode(err error) string {
	known := fault.From(err)
	if known.Kind == fault.Configuration && known.Code == "" {
		return "internal_error"
	}
	return known.CodeName()
}

func failureText(err error, unexpected string) string {
	if known := fault.From(err); known.Kind != fault.Internal && known.Kind != fault.Persistence {
		return known.Public()
	}
	return unexpected
}

func meetingKey(ctx context.Context, provider string) (string, error) {
	settings, err := module.SettingsOf(ctx, provider)
	if key := settings.Text(remote_calendar.MeetingType); key != "" {
		return key, err
	}
	return remote_calendar.UsualMeetingType, err
}

func usableScope(ctx context.Context, provider *remote_calendar.Provider, userID string) (*access.Scope, *fault.Error, error) {
	scope, err := scopeOf(ctx, userID)
	switch {
	case err != nil:
		return nil, nil, err
	case scope == nil:
		return nil, fault.New(fault.Validation, remote_calendar.CodeMemberUnavailable, "the user is no longer an active member"), nil
	case !scope.Has(provider.Permission):
		return nil, fault.New(fault.Validation, remote_calendar.CodePermissionRevoked, "the user no longer has permission to sync the calendar"), nil
	}
	return scope, nil, nil
}

func accessToken(ctx context.Context, provider *remote_calendar.Provider, userID string) (string, error) {
	key := refreshToken(provider, userID)
	kept, err := secrets.Reveal(ctx, key)
	if err != nil {
		return "", err
	}
	if kept == nil {
		return "", fault.New(fault.Validation, remote_calendar.CodeNotConnected, "the calendar is not connected")
	}
	credentials, settings, err := credentialsOf(ctx, provider)
	if err != nil {
		return "", err
	}
	endpoints, err := provider.Login.Endpoints(ctx, settings)
	if err != nil {
		return "", err
	}
	tokens, err := endpoints.Refresh(ctx, credentials, *kept, provider.RefreshScopes)
	if fault.Is(err, oauth.CodeInvalidGrant) {
		return "", fault.New(fault.Validation, remote_calendar.CodeRevoked, "the calendar authorization was revoked or expired; connect the calendar again")
	}
	if err != nil {
		return "", err
	}
	if tokens.Refresh == nil || *tokens.Refresh == *kept {
		return tokens.Access, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	return tokens.Access, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return secrets.Store(ctx, tx, key, *tokens.Refresh) })
}

type calendarSync struct {
	provider *remote_calendar.Provider
	userID   string
	account  string
	typeID   string
	all      bool
	window   remote_calendar.Window
	now      time.Time
}

type syncOutcome struct {
	cursor   *string
	imported int
	code     *string
	message  *string
}

func runSync(ctx context.Context, provider *remote_calendar.Provider, userID string) error {
	known, err := findConnection(ctx, provider.Key(), userID)
	if err != nil || known == nil || known.Status == remote_calendar.Revoked {
		return err
	}
	scope, refusal, err := usableScope(ctx, provider, userID)
	if err != nil {
		return err
	}
	const unexpected = "unexpected failure while syncing the calendar"
	if refusal != nil {
		return markFailure(ctx, provider.Key(), userID, refusal, unexpected)
	}
	outcome, err := syncConnection(access.With(ctx, scope), provider, userID, known)
	if err != nil {
		slog.Warn("calendar sync failed", "module", provider.Key(), "code", failureCode(err))
		return markFailure(ctx, provider.Key(), userID, err, unexpected)
	}
	return finishSync(ctx, provider.Key(), userID, outcome)
}

func syncConnection(ctx context.Context, provider *remote_calendar.Provider, userID string, known *connection) (*syncOutcome, error) {
	token, err := accessToken(ctx, provider, userID)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	run := &calendarSync{
		provider: provider, userID: userID, now: now, window: remote_calendar.Window{Start: now.Add(-syncedPast), End: now.Add(syncedFuture)},
	}
	if known.AccountEmail != nil {
		run.account = strings.ToLower(*known.AccountEmail)
	}
	if err := run.configure(ctx); err != nil {
		return nil, err
	}
	cursor := ""
	if known.cursor != nil {
		cursor = *known.cursor
	}
	changes, err := provider.Changes(ctx, token, cursor, run.window)
	if fault.Is(err, remote_calendar.CodeCursorExpired) {
		if err := resetCursor(ctx, provider.Key(), userID); err != nil {
			return nil, err
		}
		changes, err = provider.Changes(ctx, token, "", run.window)
	}
	if err != nil {
		return nil, err
	}
	return run.applyAll(ctx, changes), nil
}

func (s *calendarSync) configure(ctx context.Context) error {
	settings, err := module.SettingsOf(ctx, s.provider.Key())
	if err != nil {
		return err
	}
	s.all = settings.Text(remote_calendar.ImportScope) == remote_calendar.ImportAll
	key, err := meetingKey(ctx, s.provider.Key())
	if err != nil {
		return err
	}
	types, err := storedTypes(ctx, false)
	if err != nil {
		return err
	}
	for index := range types {
		if types[index].Key == key {
			s.typeID = types[index].ID
			return nil
		}
	}
	return fault.Newf(fault.Validation, remote_calendar.CodeMeetingTypeNotFound, "the activity type %s does not exist or is inactive", key)
}

func (s *calendarSync) applyAll(ctx context.Context, changes *remote_calendar.Changes) *syncOutcome {
	outcome, failures := &syncOutcome{cursor: changes.Cursor}, 0
	var first error
	for index := range changes.Events[:min(len(changes.Events), mostEvents)] {
		imported, err := s.apply(ctx, &changes.Events[index])
		switch {
		case err != nil:
			if failures++; first == nil {
				first = err
			}
		case imported:
			outcome.imported++
		}
	}
	if first != nil {
		code := failureCode(first)
		message := fmt.Sprintf("%d evento(s) não sincronizado(s): %s", failures, failureText(first, "unexpected failure while syncing the calendar"))
		outcome.code, outcome.message = &code, &message
	}
	return outcome
}

func (s *calendarSync) apply(ctx context.Context, event *remote_calendar.RemoteEvent) (bool, error) {
	if event.ID == "" || utf8.RuneCountInString(event.ID) > longestRemoteID {
		return false, nil
	}
	linked, err := linkOfRemote(ctx, s.provider.Key(), s.userID, event.ID)
	switch {
	case err != nil:
		return false, err
	case event.Canceled && linked == nil:
		return false, nil
	case event.Canceled:
		if err := remove(ctx, linked.activityID); err != nil && fault.From(err).Kind != fault.NotFound {
			return false, err
		}
		return true, deleteLink(ctx, s.provider.Key(), linked.activityID)
	case event.Start == nil || event.AllDay:
		return false, nil
	case linked == nil:
		return s.create(ctx, event)
	}
	return s.update(ctx, event, linked)
}

func (s *calendarSync) contacts(ctx context.Context, event *remote_calendar.RemoteEvent) ([]tasks.Link, error) {
	contact, enabled, err := module.EnabledEntity(ctx, crm.Contact)
	if err != nil || !enabled {
		return nil, err
	}
	var found []string
	for _, written := range event.Attendees[:min(len(event.Attendees), mostAttendees)] {
		email := strings.ToLower(strings.TrimSpace(written))
		if email == "" || email == s.account {
			continue
		}
		ids, _, err := query.List(ctx, contact, &query.Query{Filter: query.Where("email", "eq", email), Limit: 1})
		if err != nil {
			return nil, err
		}
		found = append(found, ids...)
	}
	slices.Sort(found)
	var links []tasks.Link
	for _, id := range slices.Compact(found) {
		links = append(links, tasks.Link{RecordType: crm.Contact, RecordID: id})
	}
	return links, nil
}

func meetingValues(event *remote_calendar.RemoteEvent) record.Values {
	title, minutes := strings.TrimSpace(event.Title), int64(usualMeeting)
	if title == "" {
		title = "(sem título)"
	}
	if event.End != nil {
		minutes = int64(event.End.Sub(*event.Start) / time.Minute)
	}
	values := record.Values{
		titleField: text.Cut(title, longestRemoteTitle), dueField: clock.Text(*event.Start), durationField: min(max(minutes, 0), longestDuration), descriptionField: nil,
	}
	if description := strings.TrimSpace(event.Description); description != "" {
		values[descriptionField] = text.Cut(description, longestRemoteText)
	}
	return values
}

func (s *calendarSync) create(ctx context.Context, event *remote_calendar.RemoteEvent) (bool, error) {
	if !s.window.Contains(*event.Start) {
		return false, nil
	}
	people, err := s.contacts(ctx, event)
	if err != nil || len(people) == 0 && !s.all {
		return false, err
	}
	values, ends := meetingValues(event), event.Start
	if event.End != nil {
		ends = event.End
	}
	values[typeField], values[ownerField], values[statusField] = s.typeID, s.userID, string(open)
	if ends.Before(s.now) {
		values[statusField] = string(done)
	}
	id, err := records.Create(ctx, entity, &records.Input{Values: values, Custom: record.Values{}, Extra: &details{links: &people}})
	if err != nil {
		return false, err
	}
	return true, s.remember(ctx, event, id)
}

func (s *calendarSync) remember(ctx context.Context, event *remote_calendar.RemoteEvent, id string) error {
	found, err := meetingOf(ctx, id)
	if err != nil {
		return err
	}
	if found == nil {
		return missing()
	}
	return saveLink(ctx, s.provider.Key(), &remoteLink{
		userID: s.userID, activityID: id, remoteID: event.ID, etag: event.Etag, remoteUpdated: event.UpdatedAt, localUpdated: &found.updated,
	})
}

func meetingOf(ctx context.Context, id string) (*activity, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	readable, err := query.Among(ctx, db, entity, []string{id})
	if err != nil || len(readable) == 0 {
		return nil, err
	}
	found, err := findActivities(ctx, readable)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func (s *calendarSync) update(ctx context.Context, event *remote_calendar.RemoteEvent, linked *remoteLink) (bool, error) {
	key := s.provider.Key()
	if event.UpdatedAt != nil && linked.remoteUpdated != nil && !event.UpdatedAt.After(*linked.remoteUpdated) {
		return false, nil
	}
	known, err := meetingOf(ctx, linked.activityID)
	if err != nil {
		return false, err
	}
	if known == nil {
		return false, deleteLink(ctx, key, linked.activityID)
	}
	touched := linked.localUpdated == nil || known.updated.After(*linked.localUpdated)
	if touched && event.UpdatedAt != nil && known.updated.After(*event.UpdatedAt) {
		return false, schedulePush(ctx, key, linked.activityID, &s.userID, false)
	}
	people, err := s.contacts(ctx, event)
	if err != nil {
		return false, err
	}
	links := make([]tasks.Link, 0, len(known.Links)+len(people))
	for _, link := range known.Links {
		links = append(links, tasks.Link{RecordType: link.Type, RecordID: link.ID})
	}
	for _, link := range people {
		if !slices.Contains(links, link) {
			links = append(links, link)
		}
	}
	input := &records.Input{Values: meetingValues(event), Custom: record.Values{}, Extra: &details{links: &links}}
	if err := records.Update(ctx, entity, linked.activityID, input); err != nil {
		return false, err
	}
	return true, s.remember(ctx, event, linked.activityID)
}

func push(ctx context.Context, provider *remote_calendar.Provider, wanted *remoteJob) error {
	key := provider.Key()
	linked, err := linkOf(ctx, key, wanted.ActivityID)
	if err != nil {
		return err
	}
	owner := wanted.OwnerID
	if linked != nil {
		owner = &linked.userID
	}
	if owner == nil {
		return nil
	}
	known, err := findConnection(ctx, key, *owner)
	if err != nil || known == nil || known.Status == remote_calendar.Revoked {
		return err
	}
	scope, refusal, err := usableScope(ctx, provider, *owner)
	if err != nil || refusal != nil {
		return err
	}
	ctx = access.With(ctx, scope)
	var meeting *activity
	if !wanted.Deleted {
		if meeting, err = meetingOf(ctx, wanted.ActivityID); err != nil {
			return err
		}
	}
	if meeting == nil && linked == nil {
		return nil
	}
	if meeting == nil {
		return removeRemote(ctx, provider, linked)
	}
	wantedKey, err := meetingKey(ctx, key)
	if err != nil {
		return err
	}
	event := meeting.remote()
	if meeting.Type.Key != wantedKey || meeting.Owner == nil || meeting.Owner.ID != *owner || event == nil ||
		linked != nil && linked.localUpdated != nil && !meeting.updated.After(*linked.localUpdated) {
		return nil
	}
	return sendRemote(ctx, provider, *owner, linked, meeting, event)
}

func (a *activity) remote() *remote_calendar.LocalEvent {
	if a.due == nil {
		return nil
	}
	minutes := usualMeeting
	if a.DurationMinutes != nil && *a.DurationMinutes > 0 {
		minutes = min(*a.DurationMinutes, longestDuration)
	}
	event := &remote_calendar.LocalEvent{Title: text.Cut(a.Title, longestRemoteTitle), Start: *a.due, End: a.due.Add(time.Duration(minutes) * time.Minute)}
	if a.Description != nil {
		description := text.Cut(*a.Description, longestRemoteText)
		event.Description = &description
	}
	return event
}

func removeRemote(ctx context.Context, provider *remote_calendar.Provider, linked *remoteLink) error {
	token, err := accessToken(ctx, provider, linked.userID)
	if err != nil {
		return err
	}
	if err := provider.Delete(ctx, token, linked.remoteID); err != nil && !fault.Is(err, remote_calendar.CodeEventNotFound) {
		return err
	}
	if err := deleteLink(ctx, provider.Key(), linked.activityID); err != nil {
		return err
	}
	return countExport(ctx, provider.Key(), linked.userID)
}

func sendRemote(ctx context.Context, provider *remote_calendar.Provider, owner string, linked *remoteLink, meeting *activity, event *remote_calendar.LocalEvent) error {
	token, err := accessToken(ctx, provider, owner)
	if err != nil {
		return err
	}
	var sent *remote_calendar.RemoteEvent
	if linked != nil {
		if sent, err = provider.Update(ctx, token, linked.remoteID, event); fault.Is(err, remote_calendar.CodeEventNotFound) {
			if err := deleteLink(ctx, provider.Key(), meeting.ID); err != nil {
				return err
			}
			linked = nil
		}
	}
	if linked == nil {
		sent, err = provider.Create(ctx, token, event)
	}
	if err != nil {
		return err
	}
	if sent.ID == "" || utf8.RuneCountInString(sent.ID) > longestRemoteID {
		return fault.New(fault.Internal, "", "the calendar answered with an unusable event id")
	}
	err = saveLink(ctx, provider.Key(), &remoteLink{
		userID: owner, activityID: meeting.ID, remoteID: sent.ID, etag: sent.Etag, remoteUpdated: sent.UpdatedAt, localUpdated: &meeting.updated,
	})
	if err != nil {
		return err
	}
	return countExport(ctx, provider.Key(), owner)
}
