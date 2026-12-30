package desk

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/contracts/party"
	"aphel/contracts/services"
	"aphel/contracts/tickets"
	"aphel/module"
	"aphel/organization"
	directory "aphel/party"
	"aphel/record"
)

const (
	NoReply     = "no_reply"
	OtherOrigin = "other"
	longestLine = 120
)

func Ref(id string) change.Ref { return change.Ref{Type: tickets.Ticket, ID: id} }

func IsInternal(ticket record.Values) bool { return Text(ticket, "kind") == tickets.Internal }

func ExpectsNoReply(ticket record.Values) bool {
	switch written := ticket[NoReply].(type) {
	case bool:
		return written
	case int64:
		return written != 0
	}
	return false
}

func Finished(ticket record.Values) bool {
	return Text(ticket, "resolved_at") != "" || Text(ticket, "closed_at") != ""
}

func ChannelOf(ctx context.Context, kind string) (string, error) {
	channels, err := module.Extensions[*messaging.Channel](ctx)
	if err != nil {
		return "", err
	}
	known := slices.IndexFunc(channels, func(channel *messaging.Channel) bool { return channel.Key() == kind })
	if known < 0 {
		return OtherOrigin, nil
	}
	switch channel := channels[known]; {
	case channel.Family() == messaging.WhatsApp || channel.Family() == messaging.Telegram:
		return channel.Family(), nil
	case channel.ContactKind == party.Email:
		return "email", nil
	case channel.ContactKind == party.Web:
		return "web", nil
	}
	return OtherOrigin, nil
}

func FirstLine(written string) string {
	for line := range strings.Lines(written) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if letters := []rune(line); len(letters) > longestLine {
			return string(letters[:longestLine]) + "…"
		}
		return line
	}
	return ""
}

func OnlyCompanyOf(ctx context.Context, requester string) (string, error) {
	if requester == "" {
		return "", nil
	}
	found, err := directory.CompaniesOf(ctx, requester)
	if err != nil || len(found) != 1 {
		return "", err
	}
	return found[0], nil
}

type Opening struct {
	Conversation string
	Subject      string
	Description  string
	Channel      string
	Requester    string
	Service      string
	NoReply      bool
	Internal     bool
	Company      string
	Undecided    bool
	Sender       string
}

func (o *Opening) values() record.Values {
	kind := tickets.Request
	if o.Internal {
		kind = tickets.Internal
	}
	return record.Values{
		"subject": o.Subject, "description": o.Description, "channel": o.Channel, "requester_id": OrNil(o.Requester), "organization_id": OrNil(o.Company),
		"service_id": OrNil(o.Service), NoReply: o.NoReply, "kind": kind, "sender": OrNil(o.Sender),
	}
}

func Open(ctx context.Context, opening *Opening) (string, error) {
	if opening.Company == "" && !opening.Undecided {
		company, err := OnlyCompanyOf(ctx, opening.Requester)
		if err != nil {
			return "", err
		}
		opening.Company = company
	}
	id, err := Make(ctx, tickets.Ticket, opening.values())
	if err != nil {
		return "", err
	}
	return id, Link(ctx, opening.Conversation, Ref(id))
}

func Link(ctx context.Context, conversation string, subject change.Ref) error {
	if conversation == "" {
		return nil
	}
	links, found, err := module.Provider[messaging.ConversationLinks](ctx)
	if err != nil || !found {
		return err
	}
	_, err = links.Link(ctx, conversation, subject)
	return err
}

func Catalog(ctx context.Context) (services.Catalog, error) {
	catalog, _, err := module.Provider[services.Catalog](ctx)
	return catalog, err
}

func ServiceOf(ctx context.Context, id string) (*services.Service, error) {
	catalog, err := Catalog(ctx)
	if err != nil || catalog == nil || id == "" {
		return nil, err
	}
	return catalog.Find(ctx, id)
}

func Serving(ctx context.Context, internal bool) ([]services.Service, error) {
	catalog, err := Catalog(ctx)
	if err != nil || catalog == nil {
		return nil, err
	}
	active, err := catalog.Active(ctx)
	return slices.DeleteFunc(active, func(service services.Service) bool { return !service.Serves(internal) }), err
}

func Locale(ctx context.Context) (string, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return "", err
	}
	return profile.Locale, nil
}

func MomentOf(values record.Values, key string) (time.Time, bool) {
	at, err := time.Parse(time.RFC3339, Text(values, key))
	return at.UTC(), err == nil
}

func Until(at time.Time, days int64) bool { return !at.AddDate(0, 0, int(days)).Before(clock.Now()) }
