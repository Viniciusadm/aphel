package booking

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/assignment"
	"aphel/contracts/email"
	"aphel/contracts/party"
	"aphel/contracts/people"
	"aphel/contracts/tasks"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/native"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	longestTitle       = 200
	longestDescription = 5000
	invalidBooking     = "invalid booking"
	notAnInstant       = "must be an RFC 3339 instant"
)

type bookRequest struct {
	StartsAt string         `json:"starts_at"`
	Name     string         `json:"name"`
	Email    string         `json:"email"`
	Timezone *string        `json:"timezone"`
	Locale   *string        `json:"locale"`
	Answers  map[string]any `json:"answers,default"`
	Trap     *string        `json:"website"`
}

func answerText(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(value)
	}
	written, _ := payload.Encode(value)
	return string(written)
}

func (t *meetingType) answers(written map[string]any, problems *fault.Problems) map[string]any {
	answers := map[string]any{}
	for _, asked := range t.Questions {
		text, field := answerText(written[asked.Key]), "answers."+asked.Key
		switch {
		case text == "" && asked.Required:
			problems.Check(field, "is required")
		case text == "":
		case utf8.RuneCountInString(text) > longestAnswer:
			problems.Check(field, fmt.Sprintf("must have at most %d characters", longestAnswer))
		default:
			answers[asked.Key] = text
		}
	}
	return answers
}

func (t *meetingType) wanted(request *bookRequest) (*booking, error) {
	if t.Protected && trimmed(request.Trap) != nil {
		return nil, fault.New(fault.Validation, codeRejected, "the booking could not be accepted")
	}
	var problems fault.Problems
	startsAt, valid := parseInstant(request.StartsAt)
	if !valid {
		problems.Check("starts_at", notAnInstant)
	}
	name := strings.TrimSpace(request.Name)
	if name == "" || utf8.RuneCountInString(name) > longestGuest {
		problems.Check("name", fmt.Sprintf("must have 1 to %d characters", longestGuest))
	}
	address, problem := email.NormalizeAddress(request.Email)
	if problem != "" {
		problems.Check("email", problem)
	}
	now := clock.Moment{Time: clock.Now()}
	accepted := &booking{
		ID: clock.NewID(), TypeID: t.ID, typeName: t.Name, RecordType: people.Record, Status: confirmed, GuestName: name, GuestEmail: address,
		StartsAt: clock.Moment{Time: startsAt}, EndsAt: clock.Moment{Time: startsAt.Add(minutes(t.Duration))}, CreatedAt: now, UpdatedAt: now,
		Answers: t.answers(request.Answers, &problems), GuestLocale: trimmed(request.Locale),
	}
	if zone := zoneOf(request.Timezone); zone != nil {
		accepted.GuestZone = new(zone.String())
	}
	if accepted.GuestLocale != nil && len(*accepted.GuestLocale) > longestLocale {
		accepted.GuestLocale = nil
	}
	return accepted, problems.Failure(invalidBooking)
}

func (t *meetingType) pick(ctx context.Context, tx *database.Tx, available []*host) (*host, error) {
	if t.RuleID == nil {
		return available[0], nil
	}
	source, enabled, err := module.Provider[assignment.Hosts](ctx)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, slotUnavailable()
	}
	weighted := make([]assignment.WeightedHost, len(available))
	for index, known := range available {
		weighted[index] = assignment.WeightedHost{UserID: known.id, Weight: known.weight}
	}
	picked, err := source.Pick(ctx, tx, *t.RuleID, weighted)
	if err != nil {
		return nil, err
	}
	if !picked.Tracked {
		return available[0], nil
	}
	for _, known := range available {
		if known.id == picked.UserID {
			return known, nil
		}
	}
	return nil, slotUnavailable()
}

func (t *meetingType) reserve(ctx context.Context, tx *database.Tx, known *host, at time.Time, except string) error {
	if err := lockAgenda(ctx, tx, known.id); err != nil {
		return err
	}
	booked, err := bookedBy(ctx, tx, []string{known.id}, at.Add(-aroundDays), at.Add(aroundDays), except, " FOR UPDATE")
	if err == nil && !startsWith(t.opening(known, nil, booked[known.id]).slots(at, at.Add(time.Minute), clock.Now()), at) {
		return slotUnavailable()
	}
	return err
}

func book(ctx context.Context, slug string, request *bookRequest) (*publicBooking, error) {
	t, err := resolve(ctx, slug)
	if err != nil {
		return nil, err
	}
	wanted, err := t.wanted(request)
	if err != nil {
		return nil, err
	}
	hosts, err := t.hosts(ctx)
	if err != nil {
		return nil, err
	}
	available, err := t.freeAt(ctx, hosts, wanted.StartsAt.Time, nil)
	if err != nil {
		return nil, err
	}
	if len(available) == 0 {
		return nil, slotUnavailable()
	}
	signs, err := ownSigner(ctx)
	if err != nil {
		return nil, err
	}
	for _, known := range available {
		if err := known.keepAgenda(ctx); err != nil {
			return nil, err
		}
	}
	var chosen *host
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if chosen, err = t.pick(ctx, tx, available); err != nil {
			return err
		}
		if err := t.reserve(ctx, tx, chosen, wanted.StartsAt.Time, ""); err != nil {
			return err
		}
		wanted.HostID, wanted.host = chosen.id, chosen.name
		return wanted.confirm(ctx, tx, t, chosen)
	})
	if err != nil {
		return nil, err
	}
	return wanted.public(ctx, t, chosen.agenda.zone, signs)
}

func (b *booking) confirm(ctx context.Context, tx *database.Tx, t *meetingType, chosen *host) error {
	acts := acting(ctx, chosen.id, chosen.teams)
	if err := b.meet(acts, tx, t); err != nil {
		return err
	}
	if err := b.schedule(acts, tx, t); err != nil {
		return err
	}
	if err := bookingRows.Insert(ctx, tx, b); err != nil {
		return err
	}
	return b.announce(ctx, tx, eventBooked, []change.Field{
		{Field: "status", New: confirmed}, {Field: "starts_at", New: b.StartsAt}, {Field: "host_user_id", New: b.HostID}, {Field: "contact_id", New: b.ContactID},
	})
}

func firstWith(ctx context.Context, entity *record.Entity, field, address string) (string, error) {
	found, _, err := query.List(ctx, entity, &query.Query{Filter: query.Where(field, query.Eq, address), Limit: 1})
	if err != nil || len(found) == 0 {
		return "", err
	}
	return found[0], nil
}

func knownParty(ctx context.Context, address string) (*change.Ref, error) {
	person, err := native.EntityOf(ctx, people.Record)
	if err != nil {
		return nil, err
	}
	if id, err := firstWith(ctx, person, "email", address); err != nil || id != "" {
		return &change.Ref{Type: people.Record, ID: id}, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	for _, entity := range registry.All() {
		points, declared := party.PointsOf(entity)
		if fields := points.Fields(party.Email); declared && entity.Type != people.Record && len(fields) > 0 {
			if id, err := firstWith(ctx, entity, fields[0], address); err != nil || id != "" {
				return &change.Ref{Type: entity.Type, ID: id}, err
			}
		}
	}
	return nil, nil
}

func (b *booking) meet(ctx context.Context, tx *database.Tx, t *meetingType) error {
	known, err := knownParty(ctx, strings.ToLower(b.GuestEmail))
	if err != nil {
		return err
	}
	if known != nil {
		b.RecordType, b.ContactID = known.Type, &known.ID
		return nil
	}
	first, last := splitName(b.GuestName)
	values := record.Values{"first_name": first, "email": b.GuestEmail, "owner_id": b.HostID}
	if last != nil {
		values["last_name"] = *last
	}
	refused, err := tx.Attempt(ctx, func() error { return b.createPerson(ctx, tx, t.mapped(b.Answers, values)) })
	if err != nil {
		return err
	}
	if refused != nil && len(fault.From(refused).Fields) > 0 {
		return b.createPerson(ctx, tx, values)
	}
	return refused
}

func (t *meetingType) mapped(answers map[string]any, base record.Values) record.Values {
	values, custom := record.Values{}, record.Values{}
	for name, value := range base {
		values[name] = value
	}
	for _, asked := range t.Questions {
		answer, given := answers[asked.Key]
		if asked.ContactField == nil || !given {
			continue
		}
		target := custom
		for _, name := range mappedFields {
			if name == *asked.ContactField {
				target = values
			}
		}
		target[*asked.ContactField] = answer
	}
	if len(custom) > 0 {
		values["custom_fields"] = custom
	}
	return values
}

func (b *booking) createPerson(ctx context.Context, tx *database.Tx, values record.Values) error {
	input, err := records.InputFrom(values)
	if err != nil {
		return err
	}
	created, err := people.CreateIn(ctx, tx, input)
	if err == nil {
		b.ContactID = &created.Record.ID
	}
	return err
}

func (b *booking) schedule(ctx context.Context, tx *database.Tx, t *meetingType) error {
	types, err := tasks.Types(ctx, false)
	if err != nil {
		return err
	}
	kind := ""
	for index := range types {
		if types[index].Key == meetingKey && types[index].Active {
			kind = types[index].ID
		}
	}
	if kind == "" {
		return fault.New(fault.Internal, "", "the organization has no active `meeting` activity type")
	}
	meetings, err := tasks.FindMeetings(ctx)
	if err != nil {
		return err
	}
	id, err := meetings.Schedule(ctx, tx, &tasks.Meeting{
		TypeID: kind, Title: cut(t.Name+" — "+b.GuestName, longestTitle), OwnerID: b.HostID, Record: change.Ref{Type: b.RecordType, ID: *b.ContactID},
		StartsAt: b.StartsAt.Time, Minutes: int(t.Duration), Description: new(t.described(b)),
	})
	b.ActivityID = &id
	return err
}

func (t *meetingType) answered(b *booking) (lines []string) {
	for _, asked := range t.Questions {
		if answer, given := b.Answers[asked.Key].(string); given {
			lines = append(lines, asked.Label+": "+answer)
		}
	}
	return lines
}

func (t *meetingType) described(b *booking) string {
	lines := []string{fmt.Sprintf("Agendado pelo link de agendamento por %s <%s>.", b.GuestName, b.GuestEmail)}
	if t.Place != nil {
		lines = append(lines, "Local: "+*t.Place)
	}
	return cut(strings.Join(append(lines, t.answered(b)...), "\n"), longestDescription)
}

func (b *booking) announce(ctx context.Context, tx *database.Tx, event string, changes []change.Field) error {
	if b.ContactID == nil || b.ActivityID == nil {
		return fault.New(fault.Internal, "", "a confirmed booking must have a contact and an activity")
	}
	if err := change.Publish(ctx, tx, change.Mutation{Record: &change.Ref{Type: b.RecordType, ID: *b.ContactID}, Type: event, Payload: map[string]any{
		"booking_id": b.ID, "meeting_type_id": b.TypeID, "activity_id": b.ActivityID, "contact_id": b.ContactID, "host_user_id": b.HostID,
		"starts_at": b.StartsAt, "ends_at": b.EndsAt, "records": []map[string]any{{"record_type": people.Record, "record_id": b.ContactID}},
	}}); err != nil {
		return err
	}
	if err := change.Audit(ctx, tx, change.Mutation{Record: &change.Ref{Type: bookingRecord, ID: b.ID}, Type: event, Changes: changes}); err != nil {
		return err
	}
	kind := strings.TrimPrefix(event, "meeting.")
	for _, recipient := range []string{toGuest, toHost} {
		if _, err := jobs.Enqueue(ctx, tx, jobs.Job{
			Kind: emailJob, Payload: letterJob{b.ID, kind, recipient}, UniqueKey: fmt.Sprintf("booking:%s:%d:%s:%s", b.ID, b.Revision, kind, recipient),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (b *booking) follow(ctx context.Context, tx *database.Tx, change func(ctx context.Context, meetings tasks.Meetings) error) error {
	if b.ActivityID == nil {
		return nil
	}
	scope, err := scopeOf(ctx, b.HostID)
	if err != nil || scope == nil {
		return err
	}
	acts := acting(ctx, b.HostID, scope.TeamIDs)
	meetings, err := tasks.FindMeetings(acts)
	if err != nil {
		return err
	}
	refused, err := tx.Attempt(acts, func() error { return change(acts, meetings) })
	if refused != nil && err == nil {
		slog.WarnContext(ctx, "failed to change the meeting activity", "booking_id", b.ID, "error", refused)
	}
	return err
}

func (b *booking) cancel(ctx context.Context, reason *string) error {
	if err := b.changeable(); err != nil {
		return err
	}
	if reason = trimmed(reason); reason != nil {
		reason = new(cut(*reason, longestReason))
	}
	now := clock.Moment{Time: clock.Now()}
	b.Status, b.CancelReason, b.CanceledAt, b.UpdatedAt = canceled, reason, &now, now
	b.Revision++
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := b.save(ctx, tx); err != nil {
			return err
		}
		if err := b.announce(ctx, tx, eventCanceled, []change.Field{{Field: "status", Old: confirmed, New: canceled}}); err != nil {
			return err
		}
		return b.follow(ctx, tx, func(ctx context.Context, meetings tasks.Meetings) error {
			return meetings.Cancel(ctx, tx, *b.ActivityID)
		})
	})
}
