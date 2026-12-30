package sequences

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/email"
	"aphel/contracts/party"
	"aphel/contracts/sequences"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
)

const (
	enrollmentKind = "sequences.sequence_enrollment"

	enrolled  = "sequence.enrolled"
	completed = "sequence.completed"
	exited    = "sequence.exited"

	codeInactive          = "sequence_inactive"
	codeEmpty             = "sequence_empty"
	codeAlreadyEnrolled   = "sequence_already_enrolled"
	codeWithoutEmail      = "sequence_contact_without_email"
	codeObjected          = "sequence_contact_objected"
	codeWithoutMailbox    = "no_mailbox_available"
	codeUnsupported       = "sequence_record_type_unsupported"
	codeEnrollmentMissing = "sequence_enrollment_not_found"
	codeEnrollmentOver    = "sequence_enrollment_finished"
)

type status string

const (
	active   status = "active"
	paused   status = "paused"
	finished status = "completed"
	left     status = "exited"
)

func (status) Choices() []string {
	return []string{string(active), string(paused), string(finished), string(left)}
}

type exitReason string

const (
	replied             exitReason = "replied"
	meetingBooked       exitReason = "meeting_booked"
	dealWon             exitReason = "deal_won"
	dealLost            exitReason = "deal_lost"
	bounced             exitReason = "bounced"
	objection           exitReason = "objection"
	contactGone         exitReason = "contact_deleted"
	removed             exitReason = "removed"
	contactUnavailable  exitReason = "contact_unavailable"
	enrollerUnavailable exitReason = "enroller_unavailable"
	sendFailed          exitReason = "send_failed"
	stepFailed          exitReason = "step_failed"
)

type enrollment struct {
	ID             string                     `json:"id"`
	SequenceID     string                     `json:"sequence_id"`
	SequenceName   string                     `json:"sequence_name"`
	ContactID      string                     `json:"contact_id"`
	ContactName    string                     `json:"contact_name"`
	ContactEmail   *string                    `json:"contact_email"`
	EnrolledBy     string                     `json:"enrolled_by"`
	EnrolledByName *string                    `json:"enrolled_by_name"`
	MailboxID      *string                    `json:"mailbox_id"`
	Source         sequences.EnrollmentSource `json:"source"`
	Status         status                     `json:"status"`
	Position       uint32                     `json:"current_position"`
	NextRunAt      *clock.Moment              `json:"next_run_at"`
	ExitReason     *exitReason                `json:"exit_reason"`
	ExitPosition   *uint32                    `json:"exit_position"`
	PausedAt       *clock.Moment              `json:"paused_at"`
	CompletedAt    *clock.Moment              `json:"completed_at"`
	ExitedAt       *clock.Moment              `json:"exited_at"`
	CreatedAt      clock.Moment               `json:"created_at"`
	UpdatedAt      clock.Moment               `json:"updated_at"`

	sequenceKey string
	recordType  string
	lastEmailID *string
}

type enrollmentFilter struct {
	SequenceID string
	ContactID  string
	Status     *status
}

type enrollRequest struct {
	_          payload.Strict
	ContactID  string  `json:"contact_id"`
	RecordType *string `json:"record_type"`
	MailboxID  *string `json:"mailbox_id"`
}

func enrollmentMissing() error {
	return fault.New(fault.NotFound, codeEnrollmentMissing, "sequence enrollment was not found")
}

func (e *enrollment) live() bool { return e.Status == active || e.Status == paused }

func (e *enrollment) subject() *change.Ref { return &change.Ref{Type: e.recordType, ID: e.ContactID} }

func (e *enrollment) exit(reason exitReason, now time.Time) {
	e.Status, e.ExitReason, e.ExitPosition, e.ExitedAt, e.NextRunAt, e.PausedAt = left, &reason, nil, &clock.Moment{Time: now}, nil, nil
	if e.Position > 0 {
		e.ExitPosition = new(e.Position - 1)
	}
}

func (e *enrollment) changesTo(after *enrollment) []change.Field {
	changes := []change.Field{{Field: "status", Old: e.Status, New: after.Status}}
	if after.ExitReason != nil && e.ExitReason == nil {
		changes = append(changes, change.Field{Field: "exit_reason", New: *after.ExitReason})
	}
	if e.Position != after.Position {
		changes = append(changes, change.Field{Field: "position", Old: e.Position, New: after.Position})
	}
	return changes
}

func (e *enrollment) announce(ctx context.Context, tx *database.Tx, event string, changes []change.Field) error {
	err := change.Publish(ctx, tx, change.Mutation{Record: e.subject(), Type: event, Payload: map[string]any{
		"sequence_id": e.SequenceID, "sequence_key": e.sequenceKey, "sequence_name": e.SequenceName, "enrollment_id": e.ID, "contact_id": e.ContactID,
		"enrolled_by": e.EnrolledBy, "source": e.Source, "status": e.Status, "position": e.Position, "exit_reason": e.ExitReason, "records": []change.Ref{*e.subject()},
	}})
	if err != nil {
		return err
	}
	return e.audit(ctx, tx, event, changes)
}

func (e *enrollment) audit(ctx context.Context, tx *database.Tx, event string, changes []change.Field) error {
	return change.Audit(ctx, tx, change.Mutation{Record: &change.Ref{Type: enrollmentKind, ID: e.ID}, Type: event, Changes: changes})
}

func (e *enrollment) save(ctx context.Context, tx *database.Tx, before *enrollment, event string, now time.Time) error {
	e.UpdatedAt = clock.Moment{Time: now}
	if err := saveEnrollment(ctx, tx, e); err != nil {
		return err
	}
	return e.announce(ctx, tx, event, before.changesTo(e))
}

func enrollable(ctx context.Context, wanted *string) (string, error) {
	kind := httpapi.Trimmed(wanted)
	if kind == "" {
		kind = crm.Contact
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return "", err
	}
	entity := registry.Find(kind)
	if entity == nil {
		return "", fault.New(fault.Validation, codeUnsupported, "the record type cannot be enrolled in a sequence")
	}
	if _, reachable := party.PointsOf(entity); !reachable && kind != crm.Contact {
		return "", fault.New(fault.Validation, codeUnsupported, "the record type has no contact points to send to")
	}
	return entity.Type, nil
}

type enroller struct{}

func (enroller) Enroll(ctx context.Context, wanted sequences.Enroll) (string, error) {
	made, err := enroll(ctx, &wanted)
	if err != nil {
		return "", err
	}
	return made.ID, nil
}

func enroll(ctx context.Context, wanted *sequences.Enroll) (*enrollment, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(crm.EnrollSequences); err != nil {
		return nil, err
	}
	followed, err := find(ctx, wanted.SequenceID)
	switch {
	case err != nil:
		return nil, err
	case !followed.Active:
		return nil, fault.New(fault.Validation, codeInactive, "the sequence is inactive")
	case !followed.runs():
		return nil, fault.New(fault.Validation, codeEmpty, "the sequence has no steps to execute")
	}
	kind, found, err := contactFor(ctx, wanted)
	if err != nil {
		return nil, err
	}
	sender := scope.UserID
	if wanted.EnrollAs != nil {
		sender = *wanted.EnrollAs
	}
	mailbox, err := followed.mailboxFor(ctx, scope.UserID, sender, wanted.MailboxID, found)
	if err != nil {
		return nil, err
	}
	now := clock.Moment{Time: clock.Now()}
	made := &enrollment{
		ID: clock.NewID(), SequenceID: followed.ID, SequenceName: followed.Name, sequenceKey: followed.Key, recordType: kind, ContactID: found.id, EnrolledBy: sender,
		MailboxID: mailbox, Source: wanted.Source, Status: active, NextRunAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		err := insertEnrollment(ctx, tx, made)
		if database.Duplicated(err) {
			return fault.New(fault.Conflict, codeAlreadyEnrolled, "the contact is already in this sequence")
		}
		if err != nil {
			return err
		}
		return made.announce(ctx, tx, enrolled, []change.Field{
			{Field: "sequence_id", New: made.SequenceID}, {Field: "contact_id", New: made.ContactID}, {Field: "enrolled_by", New: made.EnrolledBy}, {Field: "source", New: made.Source},
		})
	})
	if err != nil {
		return nil, err
	}
	stored, err := findEnrollment(ctx, made.ID)
	if err != nil || stored == nil {
		return nil, err
	}
	stored.ContactName, stored.ContactEmail = found.name, found.email
	return stored, nil
}

func contactFor(ctx context.Context, wanted *sequences.Enroll) (kind string, found *contact, err error) {
	contactMissing := fault.New(fault.NotFound, "contact_not_found", "contact was not found")
	id, valid := clock.ParseID(wanted.ContactID)
	if !valid {
		return "", nil, contactMissing
	}
	if kind, err = enrollable(ctx, wanted.RecordType); err != nil {
		return "", nil, err
	}
	if found, err = findContact(ctx, kind, id); err != nil {
		return "", nil, err
	}
	if found == nil {
		return "", nil, forbiddenContact()
	}
	if found.archived {
		return "", nil, contactMissing
	}
	return kind, found, nil
}

func forbiddenContact() error {
	return fault.New(fault.Forbidden, access.CodePermissionDenied, "missing permission to access this contact")
}

func (s *sequence) mailboxFor(ctx context.Context, userID, sender string, wanted *string, reached *contact) (*string, error) {
	if sender != userID {
		member, err := activeMember(ctx, sender)
		if err != nil {
			return nil, err
		}
		if !member {
			return nil, fault.New(fault.Validation, codeWithoutMailbox, "the user that would send the sequence is not an active member")
		}
	}
	mailboxMissing := fault.New(fault.NotFound, "mailbox_not_found", "mailbox was not found")
	var requested *string
	if written := httpapi.Trimmed(wanted); written != "" {
		id, valid := clock.ParseID(written)
		if !valid {
			return nil, mailboxMissing
		}
		requested = &id
	}
	found, err := sendableMailbox(ctx, sender, requested)
	if err != nil {
		return nil, err
	}
	if requested != nil && found == nil {
		return nil, mailboxMissing
	}
	if !s.sends() {
		return found, nil
	}
	if reached.email == nil {
		return nil, fault.New(fault.Validation, codeWithoutEmail, "the contact has no e-mail address")
	}
	refused, err := objects(ctx, *reached.email)
	switch {
	case err != nil:
		return nil, err
	case refused:
		return nil, fault.New(fault.Validation, codeObjected, "the contact objected to receiving tracked e-mails")
	case found == nil:
		return nil, fault.New(fault.Validation, codeWithoutMailbox, "connect a mailbox before enrolling people in a sequence that sends e-mails")
	}
	return found, nil
}

func sendableMailbox(ctx context.Context, owner string, wanted *string) (*string, error) {
	reader, found, err := module.Provider[email.AutomationReader](ctx)
	if err != nil || !found {
		return nil, err
	}
	return reader.SendableMailbox(ctx, owner, wanted)
}

func objects(ctx context.Context, address string) (bool, error) {
	reader, err := module.Require[email.AutomationReader](ctx, "email_consent_unavailable", "email consent checks are not enabled")
	if err != nil {
		return false, err
	}
	return reader.HasObjection(ctx, email.AddressHash(address))
}

func listEnrollments(ctx context.Context, wanted *enrollmentFilter, page httpapi.Page) (total int, found []enrollment, err error) {
	visible, err := readable(ctx)
	if err != nil {
		return 0, nil, err
	}
	if wanted.ContactID != "" {
		reached, err := findContact(ctx, crm.Contact, wanted.ContactID)
		if err != nil {
			return 0, nil, err
		}
		if reached == nil {
			return 0, nil, forbiddenContact()
		}
	}
	if total, found, err = findEnrollments(ctx, wanted, &visible, page.Offset(), page.Size); err != nil {
		return 0, nil, err
	}
	return total, found, identify(ctx, found)
}

func transition(ctx context.Context, written, event string, move func(*enrollment, time.Time) bool) (*enrollment, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := scope.Visible(crm.EnrollSequences)
	if err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, enrollmentMissing()
	}
	moved := make([]enrollment, 1)
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		before, err := lockEnrollment(ctx, tx, id, &visible)
		if err != nil {
			return err
		}
		if before == nil {
			return enrollmentMissing()
		}
		now := clock.Now()
		if moved[0] = *before; !move(&moved[0], now) {
			return fault.New(fault.Conflict, codeEnrollmentOver, "the enrollment is not in a state that allows this change")
		}
		return moved[0].save(ctx, tx, before, event, now)
	})
	if err != nil {
		return nil, err
	}
	return &moved[0], identify(ctx, moved)
}

func pause(ctx context.Context, id string) (*enrollment, error) {
	return transition(ctx, id, "sequence_enrollment.paused", func(moved *enrollment, now time.Time) bool {
		allowed := moved.Status == active
		moved.Status, moved.PausedAt, moved.NextRunAt = paused, &clock.Moment{Time: now}, nil
		return allowed
	})
}

func resume(ctx context.Context, id string) (*enrollment, error) {
	return transition(ctx, id, "sequence_enrollment.resumed", func(moved *enrollment, now time.Time) bool {
		allowed := moved.Status == paused
		moved.Status, moved.PausedAt, moved.NextRunAt = active, nil, &clock.Moment{Time: now}
		return allowed
	})
}

func leave(ctx context.Context, id string) (*enrollment, error) {
	return transition(ctx, id, exited, func(moved *enrollment, now time.Time) bool {
		allowed := moved.live()
		moved.exit(removed, now)
		return allowed
	})
}
