package messaging

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/messaging"
	"aphel/contracts/notifications"
	"aphel/contracts/party"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/mailtext"
	"aphel/module"
	partylookup "aphel/party"
	"aphel/records"
)

type recipient struct {
	phone  string
	userID string
	record *change.Ref
}

type outreach struct {
	channelID string
	to        recipient
	body      string
	content   messaging.Content
	template  *messaging.Content
	purpose   purpose
	about     *change.Ref
}

type target struct {
	phones []string
	links  []change.Ref
	staff  bool
}

func withoutPhone(problem string) error {
	return fault.New(fault.Validation, codeWithoutPhone, problem)
}

func international(written string) string {
	if written = strings.TrimSpace(written); !strings.HasPrefix(written, "+") {
		return ""
	}
	return mailtext.Phone(written)
}

func recordPhone(ctx context.Context, subject change.Ref) (string, error) {
	subject, err := records.Accessible(ctx, subject.Type, subject.ID, records.Reading)
	if err != nil {
		return "", err
	}
	entity, enabled, err := module.EnabledEntity(ctx, subject.Type)
	if err != nil || !enabled {
		return "", err
	}
	points, declared := party.PointsOf(entity)
	if !declared {
		return "", nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return "", err
	}
	visible, err := fields.VisibleTo(ctx, scope, entity)
	if err != nil {
		return "", err
	}
	values, err := records.Load(ctx, entity, subject.ID)
	if err != nil {
		return "", err
	}
	for _, key := range points.Fields(party.Phone) {
		written, _ := values[key].(string)
		if phone := international(written); phone != "" && !visible.Hides(key) {
			return phone, nil
		}
	}
	return "", nil
}

func (r *recipient) resolve(ctx context.Context) (*target, error) {
	found, phone := &target{}, international(r.phone)
	switch {
	case r.record != nil:
		var err error
		if phone, err = recordPhone(ctx, *r.record); err != nil {
			return nil, err
		}
		found.links = []change.Ref{*r.record}
	case r.userID != "":
		found.staff = true
		phoneOf, known, err := module.Provider[notifications.UserPhone](ctx)
		if err != nil {
			return nil, err
		}
		if known {
			written, err := phoneOf(ctx, r.userID)
			if err != nil {
				return nil, err
			}
			phone = international(textOr(written))
		}
	}
	if phone == "" {
		return nil, withoutPhone("the recipient has no phone number in international format")
	}
	found.phones = []string{phone}
	for _, other := range partylookup.PhoneVariants(phone) {
		if other != phone {
			found.phones = append(found.phones, other)
		}
	}
	return found, nil
}

func (o *outreach) chooseChannel(ctx context.Context, allowed *reach, phones []string) (*channel, *conversation, error) {
	known, err := allChannels(ctx)
	if err != nil {
		return nil, nil, err
	}
	teams := map[string][]string{}
	if !allowed.everything {
		if teams, err = teamsByChannel(ctx); err != nil {
			return nil, nil, err
		}
	}
	known = slices.DeleteFunc(known, func(one *channel) bool {
		return one.enabled == nil || one.enabled.ContactKind != party.Phone || !allowed.covers(teams[one.id])
	})
	if o.channelID != "" {
		chosen := withID(known, o.channelID)
		if chosen == nil {
			return nil, nil, noChannel()
		}
		existing, err := latestWith(ctx, chosen.id, phones...)
		return chosen, existing, err
	}
	var chosen *channel
	var latest *conversation
	for _, one := range known {
		if !one.active {
			continue
		}
		existing, err := latestWith(ctx, one.id, phones...)
		if err != nil {
			return nil, nil, err
		}
		if chosen == nil || existing != nil && (latest == nil || existing.lastMessageAt.After(latest.lastMessageAt)) {
			chosen, latest = one, existing
		}
	}
	if chosen == nil {
		return nil, nil, fault.New(fault.Conflict, codeNoPhoneChannel, "no active messaging channel sends to phone numbers")
	}
	return chosen, latest, nil
}

func (o *outreach) send(ctx context.Context) (*message, error) {
	allowed, err := currentReach(ctx, canReply)
	if err != nil {
		return nil, err
	}
	to, err := o.to.resolve(ctx)
	if err != nil {
		return nil, err
	}
	if err := refuseOptedOut(ctx, o.purpose, to.phones...); err != nil {
		return nil, err
	}
	own, existing, err := o.chooseChannel(ctx, allowed, to.phones)
	if err != nil {
		return nil, err
	}
	body, content := o.body, o.content
	if o.template != nil && !own.windowOpen(existing) {
		body, content = "", *o.template
	}
	written, err := own.compose(ctx, existing, body, content)
	if err != nil {
		return nil, err
	}
	if to.staff {
		to.links = nil
	} else {
		if to.links == nil {
			if id := contactByPeer(ctx, own.enabled.ContactKind, to.phones[0]); id != "" {
				to.links = []change.Ref{{Type: crm.Contact, ID: id}}
			}
		}
		if o.about != nil {
			to.links = append(to.links, *o.about)
		}
	}
	return to.start(ctx, own, written)
}

func (t *target) start(ctx context.Context, own *channel, written *outgoing) (queued *message, err error) {
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := lockChannel(ctx, tx, own.id); err != nil {
			return err
		}
		place, err := latestWith(ctx, own.id, t.phones...)
		if err != nil {
			return err
		}
		if place == nil {
			now := clock.Now()
			place = &conversation{id: clock.NewID(), channelID: own.id, peer: t.phones[0], status: open, lastMessageAt: now, createdAt: now}
			err = insertConversation(ctx, tx, place)
		} else {
			if err := expectsReply(ctx, place.id); err != nil {
				return err
			}
			if place, err = lockedConversation(ctx, tx, place.id); err == nil && place == nil {
				err = noConversation()
			}
		}
		if err != nil {
			return err
		}
		for _, subject := range t.links {
			added, err := addLink(ctx, tx, place.id, subject)
			if err != nil {
				return err
			}
			if added {
				place.links = append(place.links, subject)
			}
		}
		queued, err = place.append(ctx, tx, own, written)
		return err
	})
	return queued, err
}
