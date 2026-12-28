package messaging

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/messaging"
	"aphel/contracts/party"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/mailtext"
	"aphel/module"
	partylookup "aphel/party"
	"aphel/records"
)

const (
	longestReferences = 8000
	longestPersonName = 140

	nobodyActs = "no active member can act for this channel; messages are stored without contact, events or audit"
)

var errStored = errors.New("the message was stored by another delivery")

type arrival struct {
	*channel
	message   *messaging.Inbound
	actor     *access.Scope
	blocked   bool
	existing  *conversation
	contactID string
	handler   *string
	at        time.Time
	stored    *message
}

func (f *conversation) contact() string {
	if at := slices.IndexFunc(f.links, func(link change.Ref) bool { return link.Type == crm.Contact }); at >= 0 {
		return f.links[at].ID
	}
	return ""
}

func (c *channel) ingest(ctx context.Context, received *messaging.Inbound) error {
	found, err := knownMessage(ctx, c.id, received.ExternalID)
	if err != nil {
		return err
	}
	if found.id != "" {
		if found.direction != inbound {
			return nil
		}
		return completeMessage(ctx, found.id, received)
	}
	if received.SentAt != nil && time.Unix(*received.SentAt, 0).Before(c.createdAt) {
		return nil
	}
	arriving := &arrival{channel: c, message: received}
	if arriving.actor, err = c.actingScope(ctx); err != nil {
		return err
	}
	if arriving.actor == nil {
		if err := recordProblem(ctx, c.id, nobodyActs); err != nil {
			return err
		}
	} else {
		ctx = access.With(ctx, arriving.actor)
	}
	rules, err := messaging.FindSenderRules(ctx)
	if err != nil {
		return err
	}
	arriving.blocked = rules.Blocks(received.From)
	if err = transact(ctx, func(ctx context.Context, tx *database.Tx) error { return arriving.store(ctx, tx) }); errors.Is(err, errStored) {
		return nil
	}
	return err
}

func (a *arrival) store(ctx context.Context, tx *database.Tx) error {
	if err := lockChannel(ctx, tx, a.id); err != nil {
		return err
	}
	found, err := knownMessage(ctx, a.id, a.message.ExternalID)
	if err != nil || found.id != "" {
		return err
	}
	if err := a.findPlace(ctx); err != nil {
		return err
	}
	a.at = clock.Now()
	a.stored = a.incoming()
	place, reopened, err := a.open(ctx, tx)
	if err != nil {
		return err
	}
	a.stored.conversationID = place.id
	added, err := insertMessage(ctx, tx, a.stored)
	if err != nil {
		return err
	}
	if !added {
		return errStored
	}
	if a.message.HTML != nil {
		if err := saveHTML(ctx, tx, a.stored.id, a.message.HTML); err != nil {
			return err
		}
	}
	if err := keepAttachments(ctx, tx, a.stored.id, a.message.Attachments, !a.blocked); err != nil {
		return err
	}
	if a.actor == nil || a.blocked {
		return nil
	}
	return a.stored.announce(ctx, tx, messaging.EventReceived, a.channel, place, map[string]any{
		"reopened": reopened, "reply_to_unknown": a.message.InReplyTo != nil && a.existing == nil, messaging.HandlerKey: place.handler,
	})
}

func (a *arrival) findPlace(ctx context.Context) (err error) {
	if a.threaded() {
		answered := a.message.References
		if a.message.InReplyTo != nil {
			answered = append([]string{*a.message.InReplyTo}, answered...)
		}
		a.existing, err = conversationAnswering(ctx, a.id, answered)
	} else {
		a.existing, err = latestWith(ctx, a.id, a.message.From)
	}
	if err != nil {
		return err
	}
	if a.existing != nil {
		a.contactID = a.existing.contact()
	}
	if a.contactID == "" && a.actor != nil && !a.blocked {
		if a.contactID, err = a.resolveContact(ctx); err != nil {
			return err
		}
	}
	taken := a.existing != nil && (a.existing.handler != nil || a.existing.status != resolved || a.existing.assignee != nil)
	if a.blocked || taken || messaging.Automatic(a.message.Type) {
		return nil
	}
	a.handler, err = a.route(ctx)
	return err
}

func (a *arrival) incoming() *message {
	stored := &message{
		id: clock.NewID(), channelID: a.id, direction: inbound, externalID: &a.message.ExternalID, sender: a.message.From, senderName: a.message.FromName,
		subject: a.message.Subject, body: a.message.Body, kind: a.message.Type, optionID: a.message.OptionID, status: received, inReplyTo: a.message.InReplyTo,
		references: optional(mailtext.Truncate(strings.Join(a.message.References, " "), longestReferences)), createdAt: a.at,
	}
	if a.message.SentAt != nil {
		stored.providerAt = &clock.Moment{Time: time.Unix(*a.message.SentAt, 0).UTC()}
	}
	return stored
}

func (a *arrival) open(ctx context.Context, tx *database.Tx) (place *conversation, reopened bool, err error) {
	if a.existing != nil {
		if place, err = lockedConversation(ctx, tx, a.existing.id); err != nil {
			return nil, false, err
		}
	}
	direction, added := inbound, place == nil
	if added {
		place = &conversation{id: clock.NewID(), channelID: a.id, peer: a.message.From, status: open, createdAt: a.at}
	}
	if reopened = place.status == resolved; reopened {
		place.status = open
	}
	if a.handler != nil {
		place.handler = a.handler
	}
	place.unread++
	place.lastMessageAt, place.lastInboundAt, place.preview, place.direction = a.at, &clock.Moment{Time: a.at}, a.stored.preview(), &direction
	if a.message.FromName != nil {
		place.peerName = a.message.FromName
	}
	if place.subject == nil {
		place.subject = a.message.Subject
	}
	if added {
		err = insertConversation(ctx, tx, place)
	} else {
		err = saveConversation(ctx, tx, place)
	}
	if err != nil || a.contactID == "" || place.contact() != "" {
		return place, reopened, err
	}
	contact := change.Ref{Type: crm.Contact, ID: a.contactID}
	place.links = append(place.links, contact)
	_, err = addLink(ctx, tx, place.id, contact)
	return place, reopened, err
}

func (a *arrival) route(ctx context.Context) (*string, error) {
	request := &messaging.Routing{ChannelID: a.id, ChannelKind: a.kind, Reopened: a.existing != nil, New: a.existing == nil}
	if a.existing != nil {
		request.ConversationID, request.Links = a.existing.id, slices.Clone(a.existing.links)
	}
	if a.contactID != "" && (a.existing == nil || a.existing.contact() == "") {
		request.Links = append(request.Links, change.Ref{Type: crm.Contact, ID: a.contactID})
	}
	routers, err := module.Extensions[*messaging.Router](ctx)
	if err != nil {
		return nil, err
	}
	ctx = access.With(ctx, access.System())
	for _, router := range routers {
		claimed, err := router.Claims(ctx, request)
		if err != nil {
			slog.WarnContext(ctx, "conversation router failed, leaving the conversation to people", "router", router.Key, "error", err)
		} else if claimed {
			return &router.Key, nil
		}
	}
	return nil, nil
}

func contactByPeer(ctx context.Context, kind party.PointKind, peer string) string {
	if kind == party.Web {
		return ""
	}
	found, err := partylookup.FindOne(ctx, partylookup.Lookup{Kind: kind, Values: []string{peer}, Types: []string{crm.Contact}})
	if err != nil || found == nil {
		return ""
	}
	return found.ID
}

func (a *arrival) resolveContact(ctx context.Context) (string, error) {
	provider, err := a.provider()
	if err != nil {
		return "", err
	}
	if id := contactByPeer(ctx, provider.ContactKind, a.message.From); id != "" {
		return id, nil
	}
	settings, err := module.SettingsOf(ctx, moduleKey)
	if err != nil || !settings.Flag(settingCreateContacts) || !a.actor.Has(crm.CreateContacts) {
		return "", err
	}
	id, failure := a.createContact(ctx, provider.ContactKind)
	if failure != nil {
		return "", recordProblem(ctx, a.id, "contact not created: "+fault.From(failure).CodeName())
	}
	return id, nil
}

func (a *arrival) createContact(ctx context.Context, kind party.PointKind) (string, error) {
	entity, err := entityOf(ctx, crm.Contact)
	if err != nil {
		return "", err
	}
	display := a.message.From
	if a.message.FromName != nil && strings.TrimSpace(*a.message.FromName) != "" {
		display = *a.message.FromName
	}
	first, last := mailtext.SplitName(display)
	values := map[string]any{"first_name": mailtext.Truncate(first, longestPersonName)}
	if last != nil {
		values["last_name"] = mailtext.Truncate(*last, longestPersonName)
	}
	visible, err := fields.VisibleTo(ctx, a.actor, entity)
	if err != nil {
		return "", err
	}
	if points, declared := party.PointsOf(entity); declared {
		for _, key := range points.Fields(kind) {
			if visible.Active(key) != nil {
				values[key] = a.message.From
				break
			}
		}
	}
	input, err := records.InputFrom(values)
	if err != nil {
		return "", err
	}
	return records.Create(ctx, entity, input)
}

func completeMessage(ctx context.Context, id string, received *messaging.Inbound) error {
	attached, err := attachmentsOf(ctx, id)
	if err != nil {
		return err
	}
	missing := slices.DeleteFunc(slices.Clone(received.Attachments), func(item messaging.Attachment) bool {
		return item.MediaRef == nil || slices.ContainsFunc(attached, func(known *attachment) bool { return same(known.mediaRef, item.MediaRef) })
	})
	if len(missing) > 0 {
		if err := transact(ctx, func(ctx context.Context, tx *database.Tx) error { return keepAttachments(ctx, tx, id, missing, true) }); err != nil {
			return err
		}
	}
	_, err = refresh(ctx, id, received)
	return err
}

func refresh(ctx context.Context, id string, received *messaging.Inbound) (bool, error) {
	if received.HTML == nil && received.Body == "" {
		return false, nil
	}
	stored, err := storedMessage(ctx, id)
	if err != nil || stored == nil {
		return false, err
	}
	if (stored.designed != nil) == (received.HTML != nil) && stored.body == received.Body {
		return false, nil
	}
	before := stored.preview()
	refreshed := *stored
	refreshed.body = received.Body
	return true, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if received.HTML != nil {
			if err := saveHTML(ctx, tx, id, received.HTML); err != nil {
				return err
			}
		}
		return rewriteBody(ctx, tx, stored, refreshed.body, before, refreshed.preview())
	})
}
