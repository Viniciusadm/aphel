package messaging

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/channels"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/module"
	"aphel/records"
)

const (
	canView   access.Permission = "messaging.view"
	canReply  access.Permission = "messaging.reply"
	canManage access.Permission = "messaging.manage_channels"
)

type reach struct {
	everything bool
	userID     string
	teams      []string
}

func reachOf(scope *access.Scope, permission access.Permission) (*reach, error) {
	visible, err := scope.Visible(permission)
	if err != nil {
		return nil, err
	}
	if scope.IsSystem() || scope.Automation() != "" || visible.Reach == access.Organization {
		return &reach{everything: true}, nil
	}
	found := &reach{userID: scope.UserID}
	if visible.Reach == access.Team {
		found.teams = visible.TeamIDs
	}
	return found, nil
}

func currentReach(ctx context.Context, permission access.Permission) (*reach, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return reachOf(scope, permission)
}

func (r *reach) covers(teams []string) bool {
	return r.everything || slices.ContainsFunc(teams, func(team string) bool { return slices.Contains(r.teams, team) })
}

func (r *reach) includes(ctx context.Context, found *conversation) (bool, error) {
	if r.everything || found.assignee != nil && *found.assignee == r.userID {
		return true, nil
	}
	teams, err := teamsByChannel(ctx, found.channelID)
	if err != nil || r.covers(teams[found.channelID]) {
		return err == nil, err
	}
	for _, link := range found.links {
		if readable, err := ownedAndReadable(ctx, link.Type, link.ID); readable || err != nil {
			return readable, err
		}
	}
	return false, nil
}

func ownedAndReadable(ctx context.Context, kind, id string) (bool, error) {
	owned, err := messaging.OwnsConversations(ctx, kind)
	if err != nil || !owned {
		return false, err
	}
	_, refusal := records.Accessible(ctx, kind, id, records.Reading)
	return refusal == nil, nil
}

func reachable(ctx context.Context, permission access.Permission, written string) (*conversation, error) {
	allowed, err := currentReach(ctx, permission)
	if err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, noConversation()
	}
	found, err := storedConversation(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, noConversation()
	}
	included, err := allowed.includes(ctx, found)
	if err == nil && !included {
		err = noConversation()
	}
	return found, err
}

func withProviders(ctx context.Context, found ...*channel) error {
	compiled, err := channels.Compiled(ctx)
	if err != nil {
		return err
	}
	enabled, err := channels.All(ctx)
	if err != nil {
		return err
	}
	pick := func(known []*messaging.Channel, kind string) *messaging.Channel {
		if at := slices.IndexFunc(known, func(provider *messaging.Channel) bool { return provider.Key() == kind }); at >= 0 {
			return known[at]
		}
		return nil
	}
	for _, stored := range found {
		stored.compiled, stored.enabled = pick(compiled, stored.kind), pick(enabled, stored.kind)
	}
	return nil
}

func findChannel(ctx context.Context, id string) (*channel, error) {
	found, err := storedChannel(ctx, id)
	if err != nil || found == nil {
		return nil, err
	}
	return found, withProviders(ctx, found)
}

func requireChannel(ctx context.Context, written string) (*channel, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, noChannel()
	}
	found, err := findChannel(ctx, id)
	if err == nil && found == nil {
		err = noChannel()
	}
	return found, err
}

func allChannels(ctx context.Context) ([]*channel, error) {
	found, err := storedChannels(ctx)
	if err != nil {
		return nil, err
	}
	return found, withProviders(ctx, found...)
}

func withID(found []*channel, id string) *channel {
	if at := slices.IndexFunc(found, func(known *channel) bool { return known.id == id }); at >= 0 {
		return found[at]
	}
	return nil
}

func scopeOf(ctx context.Context, userID string) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := app.LoadScope(ctx, userID)
	if err != nil || scope == nil || !slices.Contains(scope.Modules, moduleKey) {
		return nil, err
	}
	return scope, nil
}

func (c *channel) actingScope(ctx context.Context) (*access.Scope, error) {
	if c.actingUser != nil {
		if scope, err := scopeOf(ctx, *c.actingUser); scope != nil || err != nil {
			return scope, err
		}
	}
	settings, err := module.SettingsOf(ctx, moduleKey)
	if err != nil {
		return nil, err
	}
	if email := settings.Text(settingActingUser); email != "" {
		userID, err := activeUserWithEmail(ctx, email)
		if err != nil {
			return nil, err
		}
		if userID != "" {
			if scope, err := scopeOf(ctx, userID); scope != nil || err != nil {
				return scope, err
			}
		}
	}
	return scopeOf(ctx, c.createdBy)
}

func (c *channel) sendingScope(ctx context.Context, userID *string) (*access.Scope, error) {
	if userID != nil {
		if scope, err := scopeOf(ctx, *userID); scope != nil || err != nil {
			return scope, err
		}
	}
	return c.actingScope(ctx)
}
