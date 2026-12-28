package email

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/email"
	"aphel/contracts/mailboxes"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/redaction"
	"aphel/secrets"
)

const (
	codeObjectionExists  = "email_tracking_objection_exists"
	codeObjectionMissing = "email_tracking_objection_not_found"
	codeLinkMissing      = "email_tracking_link_not_found"

	eventTrackingChanged  = "email_tracking.updated"
	eventObjectionRemoved = "email_tracking.objection_removed"
)

var trackingKey = secrets.Organization("email_tracking_key")

type TrackingSettings struct {
	_             payload.Strict
	OpensEnabled  bool `json:"opens_enabled"`
	ClicksEnabled bool `json:"clicks_enabled"`
	DefaultOn     bool `json:"default_on"`
}

func (s *TrackingSettings) anyEnabled() bool { return s.OpensEnabled || s.ClicksEnabled }

type Objection struct {
	ID        string       `json:"id" db:"id,key"`
	Hash      string       `json:"-" db:"address_hash"`
	Label     string       `json:"label" db:"label,audit"`
	Reason    *string      `json:"reason" db:"reason"`
	CreatedBy *string      `json:"created_by" db:"created_by"`
	CreatedAt clock.Moment `json:"created_at" db:"created_at"`
}

type ObjectionRequest struct {
	_       payload.Strict
	Address string  `json:"address"`
	Reason  *string `json:"reason"`
}

func signingKey(ctx context.Context) (signer, error) {
	stored, err := secrets.Reveal(ctx, trackingKey)
	if err != nil || stored == nil {
		return nil, err
	}
	return readSigner(*stored), nil
}

func ensureSigningKey(ctx context.Context) (signer, error) {
	key, err := signingKey(ctx)
	if err != nil || key != nil {
		return key, err
	}
	if _, err := secrets.StoreIfAbsent(ctx, trackingKey, newSigningKey()); err != nil {
		return nil, err
	}
	if key, err = signingKey(ctx); err == nil && key == nil {
		err = fault.New(fault.Internal, "", "e-mail tracking key was not stored")
	}
	return key, err
}

func showTracking(ctx context.Context) (*TrackingSettings, error) {
	if _, err := requireReader(ctx); err != nil {
		return nil, err
	}
	return trackingSettings(ctx)
}

func updateTracking(ctx context.Context, wanted TrackingSettings) (*TrackingSettings, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	current, err := trackingSettings(ctx)
	if err != nil {
		return nil, err
	}
	if wanted.anyEnabled() {
		if _, err := ensureSigningKey(ctx); err != nil {
			return nil, err
		}
	}
	if *current == wanted {
		return current, nil
	}
	var changes []change.Field
	for _, option := range []struct {
		name     string
		old, new bool
	}{
		{"opens_enabled", current.OpensEnabled, wanted.OpensEnabled}, {"clicks_enabled", current.ClicksEnabled, wanted.ClicksEnabled}, {"default_on", current.DefaultOn, wanted.DefaultOn},
	} {
		if option.old != option.new {
			changes = append(changes, change.Field{Field: option.name, Old: option.old, New: option.new})
		}
	}
	return &wanted, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveTracking(ctx, tx, &wanted); err != nil {
			return err
		}
		return announce(ctx, tx, eventTrackingChanged, wanted, nil, changes)
	})
}

func listObjections(ctx context.Context) ([]Objection, error) {
	if err := access.Require(ctx, canProtect); err != nil {
		return nil, err
	}
	found, err := everyObjection(ctx)
	return append([]Objection{}, found...), err
}

func addObjection(ctx context.Context, request ObjectionRequest) (*Objection, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(canProtect); err != nil {
		return nil, err
	}
	var problems fault.Problems
	address, problem := contract.NormalizeAddress(request.Address)
	problems.Check("address", problem)
	reason := tidyReason(request.Reason, &problems)
	if err := problems.Failure("invalid objection"); err != nil {
		return nil, err
	}
	added := &Objection{ID: clock.NewID(), Hash: contract.AddressHash(address), Label: redaction.MaskEmail(address), Reason: reason, CreatedBy: &scope.UserID}
	objected.Touch(added, clock.Now(), true)
	return added, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := objected.Insert(ctx, tx, added); err != nil {
			if database.Duplicated(err) {
				err = fault.New(fault.Conflict, codeObjectionExists, "this address already objected to e-mail tracking")
			}
			return err
		}
		return added.announce(ctx, tx, contract.EventObjectionAdded)
	})
}

func (o *Objection) announce(ctx context.Context, tx *database.Tx, event string) error {
	return announce(ctx, tx, event, map[string]any{"objection_id": o.ID, "label": o.Label}, nil, []change.Field{{Field: "label", New: o.Label}})
}

func removeObjection(ctx context.Context, written string) error {
	if err := access.Require(ctx, canProtect); err != nil {
		return err
	}
	missing := fault.New(fault.NotFound, codeObjectionMissing, "tracking objection was not found")
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return missing
	}
	found, err := findObjection(ctx, id)
	if err != nil {
		return err
	}
	if found == nil {
		return missing
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := objected.Delete(ctx, tx, found); err != nil {
			return err
		}
		return found.announce(ctx, tx, eventObjectionRemoved)
	})
}

func noLink() error { return fault.New(fault.NotFound, codeLinkMissing, "link was not found") }

func trackedBy(ctx context.Context, written string) (*token, *Message, error) {
	read := readToken(written)
	if read == nil {
		return nil, nil, nil
	}
	key, err := signingKey(ctx)
	if err != nil || key == nil || !read.signedWith(key) {
		return nil, nil, err
	}
	message, err := findMessage(ctx, read.emailID)
	if err != nil || message == nil || message.Direction != outbound || !message.tracked || message.Status != sent {
		return nil, nil, err
	}
	return read, message, nil
}

func recordOpen(ctx context.Context, written, viewer string) error {
	read, message, err := trackedBy(ctx, written)
	if err != nil || read == nil || read.position != openMark {
		return err
	}
	settings, err := trackingSettings(ctx)
	if err != nil || !settings.OpensEnabled {
		return err
	}
	if counted, err := counts(ctx, message, viewer); err != nil || !counted {
		return err
	}
	return engage(ctx, message, openedMail, contract.EventOpened, nil)
}

func recordClick(ctx context.Context, written, viewer string) (string, error) {
	read, message, err := trackedBy(ctx, written)
	if err != nil {
		return "", err
	}
	if read == nil || read.position == openMark {
		return "", noLink()
	}
	address, err := trackedLink(ctx, message.ID, int(read.position))
	if err != nil {
		return "", err
	}
	if address == nil {
		return "", noLink()
	}
	settings, err := trackingSettings(ctx)
	if err != nil || !settings.ClicksEnabled {
		return *address, err
	}
	counted, err := counts(ctx, message, viewer)
	if err != nil {
		return "", err
	}
	if counted {
		if err := engage(ctx, message, clickedMail, contract.EventClicked, map[string]any{"link_position": read.position}); err != nil {
			slog.Warn("failed to record an e-mail click", "error", err)
		}
	}
	return *address, nil
}

func counts(ctx context.Context, message *Message, viewer string) (bool, error) {
	if viewer != "" {
		if message.CreatedBy != nil && *message.CreatedBy == viewer {
			return false, nil
		}
		mailbox, err := findMailbox(ctx, message.mailboxID)
		if err != nil || mailbox != nil && mailbox.ownerID == viewer {
			return false, err
		}
	}
	var hashes []string
	for index := range message.Participants {
		if participant := &message.Participants[index]; participant.Role != fromRole {
			hashes = append(hashes, contract.AddressHash(participant.Address))
		}
	}
	refused, err := anyObjection(ctx, hashes)
	return !refused, err
}

func engage(ctx context.Context, message *Message, reached engagement, event string, extra map[string]any) error {
	now := clock.Now()
	ctx = change.By(ctx, systemActor)
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		first, err := recordEngagement(ctx, tx, message.ID, reached, now)
		if err != nil || !first {
			return err
		}
		if event == "" {
			event = "email.replied"
		} else {
			happened, err := happeningOf(ctx, message, extra)
			if err != nil {
				return err
			}
			if err := happened.publish(ctx, tx, event); err != nil {
				return err
			}
		}
		return change.Audit(ctx, tx, change.Mutation{Record: message.ref(), Type: event, Changes: []change.Field{{Field: reached.moment, New: clock.ExactAt(now)}}})
	})
}

func detectReply(ctx context.Context, event change.Event) error {
	var happened struct {
		EmailID string `json:"email_id"`
	}
	if err := payload.Decode(event.Payload, &happened); err != nil || happened.EmailID == "" {
		return nil
	}
	ctx = access.With(ctx, access.System())
	message, err := findMessage(ctx, happened.EmailID)
	if err != nil || message == nil || message.Direction != inbound {
		return err
	}
	for _, header := range message.answered() {
		original, err := messageWithHeader(ctx, header)
		if err != nil {
			return err
		}
		if original == nil || original.Direction != outbound || original.mailboxID != message.mailboxID || original.Status != sent {
			continue
		}
		switch message.Kind {
		case mailboxes.Bounce:
			return engage(ctx, original, bouncedMail, contract.EventBounced, map[string]any{"bounce_email_id": message.ID})
		case mailboxes.Message:
			return engage(ctx, original, repliedMail, "", nil)
		}
		return nil
	}
	return nil
}

func (m *Message) answered() []string {
	var headers []string
	add := func(header *string) {
		if header != nil && !slices.Contains(headers, *header) {
			headers = append(headers, *header)
		}
	}
	if m.Kind == mailboxes.Bounce {
		add(m.reportFor)
	}
	add(m.inReplyTo)
	for index := range slices.Backward(m.references) {
		add(&m.references[index])
	}
	return headers
}
