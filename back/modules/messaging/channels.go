package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/channels"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/fault"
	"aphel/mailtext"
	"aphel/organization"
	"aphel/payload"
	"aphel/secrets"
	"aphel/text"
)

const (
	mostChannels    = 50
	mostTeams       = 20
	longestSecret   = 4096
	longestName     = 120
	longestTemplate = 512
	longestLanguage = 16

	eventChannelCreated = "messaging_channel.created"
	eventChannelUpdated = "messaging_channel.updated"
	eventChannelDeleted = "messaging_channel.deleted"
)

type kindName string

func (k *kindName) Accept(value any) error {
	written, ok := value.(string)
	if !ok {
		return errors.New("invalid type: expected a string")
	}
	if !messaging.ValidKind(written) {
		return errors.New("invalid channel kind")
	}
	*k = kindName(written)
	return nil
}

type NoticesRequest struct {
	Enabled  bool    `json:"enabled"`
	Template *string `json:"template_name"`
	Language *string `json:"template_language"`
}

type ChannelRequest struct {
	Kind       *kindName         `json:"kind"`
	Name       string            `json:"name"`
	Active     *bool             `json:"is_active"`
	ActingUser *payload.UUID     `json:"acting_user_id"`
	Config     json.RawMessage   `json:"config"`
	Secrets    map[string]string `json:"secrets,default"`
	Clear      []string          `json:"clear_secrets,default"`
	Notices    *NoticesRequest   `json:"notices"`
	Teams      *[]payload.UUID   `json:"team_ids"`
}

type ChannelView struct {
	reference
	Active     bool             `json:"is_active"`
	Status     string           `json:"status"`
	LastError  *string          `json:"last_error"`
	CheckedAt  *clock.Moment    `json:"last_checked_at"`
	PolledAt   *clock.Moment    `json:"last_polled_at"`
	ActingUser *string          `json:"acting_user_id"`
	CreatedBy  string           `json:"created_by"`
	Config     *map[string]any  `json:"config"`
	Secrets    *map[string]bool `json:"secrets"`
	WebhookURL *string          `json:"webhook_url"`
	Notices    Notices          `json:"notices"`
	TeamIDs    []string         `json:"team_ids"`
	CreatedAt  clock.Moment     `json:"created_at"`
	UpdatedAt  clock.Moment     `json:"updated_at"`
}

func (c *channel) view(teams []string) ChannelView {
	return ChannelView{
		reference: c.reference(), Active: c.active, Status: c.status, CheckedAt: c.checkedAt, PolledAt: c.polledAt, ActingUser: c.actingUser, CreatedBy: c.createdBy,
		Notices: c.notices, TeamIDs: append([]string{}, teams...), CreatedAt: clock.Moment{Time: c.createdAt}, UpdatedAt: clock.Moment{Time: c.updatedAt},
	}
}

func views(ctx context.Context, found []*channel, teams map[string][]string, manages bool) ([]ChannelView, error) {
	shown := make([]ChannelView, len(found))
	for index, one := range found {
		shown[index] = one.view(teams[one.id])
	}
	if !manages || len(found) == 0 {
		return shown, nil
	}
	configured, err := configuredSecrets(ctx, found...)
	if err != nil {
		return nil, err
	}
	config, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	for index, one := range found {
		shown[index].LastError, shown[index].Config, shown[index].Secrets = one.lastError, &one.config, new(configured[one.id])
		if one.enabled != nil && one.enabled.WebhookURL != nil {
			shown[index].WebhookURL = optional(one.enabled.WebhookURL(strings.TrimRight(config.BaseURL(), "/"), one.id))
		}
	}
	return shown, nil
}

func (c *channel) shown(ctx context.Context) (*ChannelView, error) {
	teams, err := teamsByChannel(ctx, c.id)
	if err != nil {
		return nil, err
	}
	found, err := views(ctx, []*channel{c}, teams, true)
	if err != nil {
		return nil, err
	}
	return &found[0], nil
}

func listChannels(ctx context.Context) ([]ChannelView, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	allowed := &reach{everything: true}
	manages := scope.Has(canManage)
	if !manages {
		if allowed, err = reachOf(scope, canView); err != nil {
			return nil, err
		}
	}
	found, err := allChannels(ctx)
	if err != nil {
		return nil, err
	}
	teams, err := teamsByChannel(ctx)
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(one *channel) bool { return !allowed.covers(teams[one.id]) })
	return views(ctx, found, teams, manages)
}

func managed(ctx context.Context, id string) (*channel, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	return requireChannel(ctx, id)
}

func getChannel(ctx context.Context, id string) (*ChannelView, error) {
	found, err := managed(ctx, id)
	if err != nil {
		return nil, err
	}
	return found.shown(ctx)
}

func listProviders(ctx context.Context) ([]messaging.Definition, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	known, err := channels.All(ctx)
	definitions := make([]messaging.Definition, len(known))
	for index, provider := range known {
		definitions[index] = provider.Definition
	}
	return definitions, err
}

type draft struct {
	*channel
	secrets  map[string]string
	clear    []string
	teams    *[]string
	problems fault.Problems
}

func (d *draft) takeSecrets(request *ChannelRequest, configured map[string]bool) {
	names, required := secretNames(d.enabled, false), secretNames(d.enabled, true)
	for _, name := range slices.Sorted(maps.Keys(request.Secrets)) {
		value := strings.TrimSpace(request.Secrets[name])
		switch {
		case !slices.Contains(names, name):
			d.problems.Check("secrets."+name, "credencial desconhecida")
		case len(value) > longestSecret:
			d.problems.Check("secrets."+name, "valor longo demais")
		case value != "":
			d.secrets[name] = value
		}
	}
	for _, name := range request.Clear {
		if slices.Contains(required, name) || !slices.Contains(names, name) {
			d.problems.Check("clear_secrets."+name, "esta credencial não pode ser removida")
		} else if d.secrets[name] == "" {
			d.clear = append(d.clear, name)
		}
	}
	for _, name := range required {
		if !configured[name] && d.secrets[name] == "" {
			d.problems.Check("secrets."+name, "credencial obrigatória")
		}
	}
}

func (d *draft) takeNotices(request *NoticesRequest) {
	if request == nil {
		return
	}
	tidy := func(written *string, most int) *string {
		return optional(text.Cut(strings.TrimSpace(textOr(written)), most))
	}
	d.notices = Notices{request.Enabled, tidy(request.Template, longestTemplate), tidy(request.Language, longestLanguage)}
	if (d.notices.Template == nil) != (d.notices.Language == nil) {
		d.problems.Check("notices.template_language", "informe o nome e o idioma do modelo juntos")
	}
}

func (d *draft) takePeople(ctx context.Context, request *ChannelRequest) error {
	d.actingUser = (*string)(request.ActingUser)
	if d.actingUser != nil {
		scope, err := scopeOf(ctx, *d.actingUser)
		if err != nil {
			return err
		}
		if scope == nil {
			d.problems.Check("acting_user_id", "o usuário precisa ser membro ativo da organização")
		}
	}
	d.takeNotices(request.Notices)
	if request.Teams == nil {
		return nil
	}
	teams := []string{}
	for _, team := range *request.Teams {
		if !slices.Contains(teams, string(team)) {
			teams = append(teams, string(team))
		}
	}
	d.teams = &teams
	if len(teams) > mostTeams {
		d.problems.Check("team_ids", fmt.Sprintf("escolha até %d equipes", mostTeams))
		return nil
	}
	known, err := countTeams(ctx, teams)
	if err == nil && known != len(teams) {
		d.problems.Check("team_ids", "equipe não encontrada")
	}
	return err
}

func (d *draft) takeConfig(written json.RawMessage) error {
	var given any
	if err := json.Unmarshal(written, &given); err != nil {
		return err
	}
	config, _ := given.(map[string]any)
	normalized, problems := d.enabled.Check(config)
	d.problems = append(d.problems, problems...)
	stored, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	d.config = nil
	return json.Unmarshal(stored, &d.config)
}

func (d *draft) take(ctx context.Context, request *ChannelRequest, configured map[string]bool) error {
	if request.Kind != nil && string(*request.Kind) != d.kind {
		d.problems.Check("kind", "o tipo do canal não pode mudar")
	}
	if _, err := d.provider(); err != nil {
		return err
	}
	if d.name = mailtext.SingleLine(request.Name, 200); d.name == "" || len([]rune(d.name)) > longestName {
		d.problems.Check("name", "informe um nome de até 120 caracteres")
	}
	if err := d.takeConfig(request.Config); err != nil {
		return err
	}
	d.takeSecrets(request, configured)
	if err := d.takePeople(ctx, request); err != nil {
		return err
	}
	if request.Active != nil {
		d.active = *request.Active
	}
	if len(d.problems) > 0 {
		return refused(codeChannelInvalid, "invalid channel", d.problems...)
	}
	return nil
}

func described(c *channel) []any {
	if c == nil {
		return make([]any, 6)
	}
	var actingUser any
	if c.actingUser != nil {
		actingUser = *c.actingUser
	}
	return []any{c.kind, c.name, c.active, actingUser, c.config, c.notices}
}

func audited(before, after *channel, touched []string) []change.Field {
	var changes []change.Field
	old, now := described(before), described(after)
	for index, name := range []string{"kind", "name", "is_active", "acting_user_id", "config", "notices"} {
		if !reflect.DeepEqual(old[index], now[index]) {
			changes = append(changes, change.Field{Field: name, Old: old[index], New: now[index]})
		}
	}
	for _, name := range touched {
		changes = append(changes, change.Redacted("secrets."+name))
	}
	return changes
}

func (c *channel) announce(ctx context.Context, tx *database.Tx, event string, changes []change.Field) error {
	about := map[string]any{"channel_id": c.id, "kind": c.kind, "name": c.name}
	if event != eventChannelDeleted {
		about["is_active"] = c.active
	}
	return change.Record(ctx, tx, change.Mutation{Type: event, Payload: about, Changes: changes})
}

func (d *draft) save(ctx context.Context, before *channel) error {
	teamsBefore, event := map[string][]string{}, eventChannelCreated
	if before != nil {
		event = eventChannelUpdated
		if d.teams != nil {
			var err error
			if teamsBefore, err = teamsByChannel(ctx, d.id); err != nil {
				return err
			}
		}
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveChannel(ctx, tx, d.channel, before == nil); err != nil {
			return err
		}
		touched := slices.Sorted(maps.Keys(d.secrets))
		for _, name := range touched {
			if err := secrets.Store(ctx, tx, d.secretKey(name), d.secrets[name]); err != nil {
				return err
			}
		}
		for _, name := range d.clear {
			if err := secrets.Remove(ctx, tx, d.secretKey(name)); err != nil {
				return err
			}
		}
		changes := audited(before, d.channel, append(touched, d.clear...))
		if d.teams != nil && !slices.Equal(*d.teams, teamsBefore[d.id]) {
			if err := saveTeams(ctx, tx, d.id, *d.teams); err != nil {
				return err
			}
			changes = append(changes, change.Field{Field: "team_ids", Old: append([]string{}, teamsBefore[d.id]...), New: *d.teams})
		}
		return d.announce(ctx, tx, event, changes)
	})
}

func createChannel(ctx context.Context, request ChannelRequest) (*ChannelView, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(canManage); err != nil {
		return nil, err
	}
	total, err := countChannels(ctx)
	if err != nil {
		return nil, err
	}
	if total >= mostChannels {
		return nil, fault.New(fault.Conflict, codeChannelLimit, "the limit of 50 channels was reached")
	}
	if request.Kind == nil {
		return nil, fault.Field("invalid channel", "kind", "escolha WhatsApp ou e-mail")
	}
	now := clock.Now()
	added := &draft{secrets: map[string]string{}, channel: &channel{
		id: clock.NewID(), kind: string(*request.Kind), active: true, status: statusPending, createdBy: scope.UserID, createdAt: now, updatedAt: now,
	}}
	if err := withProviders(ctx, added.channel); err != nil {
		return nil, err
	}
	if err := added.take(ctx, &request, nil); err != nil {
		return nil, err
	}
	if err := added.save(ctx, nil); err != nil {
		return nil, err
	}
	return added.shown(ctx)
}

func updateChannel(ctx context.Context, id string, request ChannelRequest) (*ChannelView, error) {
	before, err := managed(ctx, id)
	if err != nil {
		return nil, err
	}
	configured, err := configuredSecrets(ctx, before)
	if err != nil {
		return nil, err
	}
	after := *before
	changed := &draft{channel: &after, secrets: map[string]string{}}
	if err := changed.take(ctx, &request, configured[before.id]); err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(before.config, after.config) || len(changed.secrets) > 0 || len(changed.clear) > 0 {
		after.status, after.lastError = statusPending, nil
	}
	if slices.ContainsFunc([]string{"imap_host", "imap_port", "imap_username"}, func(key string) bool { return !reflect.DeepEqual(before.config[key], after.config[key]) }) {
		after.fetched = messaging.FetchState{}
	}
	after.updatedAt = clock.Now()
	if err := changed.save(ctx, before); err != nil {
		return nil, err
	}
	return after.shown(ctx)
}

func removeChannel(ctx context.Context, id string) error {
	found, err := managed(ctx, id)
	if err != nil {
		return err
	}
	used, err := channelInUse(ctx, found.id)
	if err != nil {
		return err
	}
	if used {
		return fault.New(fault.Conflict, codeChannelInUse, "the channel has conversations; deactivate it to keep the history")
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := deleteChannel(ctx, tx, found.id); err != nil {
			return err
		}
		if err := found.forgetCredentials(ctx, tx); err != nil {
			return err
		}
		return found.announce(ctx, tx, eventChannelDeleted, audited(found, nil, nil))
	})
}
