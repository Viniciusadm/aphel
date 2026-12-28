package guest

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/fields/settings"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/organization"
	"aphel/payload"
	"aphel/query"
	"aphel/secrets"
	"aphel/tenant"
)

const (
	mostItems         = 500
	longestCollection = 64
	longestItem       = 128
	sequences         = "_sequences"
)

func checkItem(collection string, id *string) error {
	if collection == "" || len(collection) > longestCollection {
		return invalid("the collection must have 1 to 64 characters")
	}
	if id != nil && (*id == "" || len(*id) > longestItem) {
		return invalid("the id must have 1 to 128 characters")
	}
	return nil
}

func (c *call) kvGet(ctx context.Context, collection, id string) (*string, error) {
	if err := checkItem(collection, &id); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := store.Get(ctx, db, c.plugin.Key, collection, id)
	if err != nil || found == nil {
		return nil, err
	}
	written := string(found.Value)
	return &written, nil
}

func value(written string) (json.RawMessage, error) {
	if !json.Valid([]byte(written)) {
		return nil, invalid("the plugin sent invalid JSON")
	}
	return json.RawMessage(written), nil
}

func (c *call) kvSet(ctx context.Context, collection, id, written string) (nothing, error) {
	if err := checkItem(collection, &id); err != nil {
		return nothing{}, err
	}
	content, err := value(written)
	if err != nil {
		return nothing{}, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nothing{}, err
	}
	return nothing{}, store.Set(ctx, db, c.plugin.Key, collection, id, content)
}

func (c *call) kvSetIfAbsent(ctx context.Context, collection, id, written string) (bool, error) {
	if err := checkItem(collection, &id); err != nil {
		return false, err
	}
	content, err := value(written)
	if err != nil {
		return false, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return store.SetIfAbsent(ctx, db, c.plugin.Key, collection, id, content)
}

func (c *call) kvDelete(ctx context.Context, collection, id string) (nothing, error) {
	if err := checkItem(collection, &id); err != nil {
		return nothing{}, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nothing{}, err
	}
	return nothing{}, store.Remove(ctx, db, c.plugin.Key, collection, id)
}

func (c *call) kvIncrement(ctx context.Context, collection, id string, delta int64) (int64, error) {
	if err := checkItem(collection, &id); err != nil {
		return 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return store.Increment(ctx, db, c.plugin.Key, collection, id, delta)
}

func (c *call) nextNumber(ctx context.Context, sequence string) (int64, error) {
	next, err := c.kvIncrement(ctx, sequences, sequence, 1)
	if err == nil && next < 0 {
		err = fault.New(fault.Conflict, "plugin_kv_not_a_counter", "the sequence was set to a negative value")
	}
	return next, err
}

func (c *call) kvList(ctx context.Context, collection string) ([]Pair, error) {
	if err := checkItem(collection, nil); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	items, err := store.Items(ctx, db, c.plugin.Key, collection, mostItems)
	found := make([]Pair, len(items))
	for index, item := range items {
		found[index] = Pair{item.ID, string(item.Value)}
	}
	return found, err
}

func (c *call) settings(context.Context) (string, error) { return encoded(c.plugin.Settings) }

func (c *call) hookState(context.Context) (string, error) {
	if c.state == nil {
		return "null", nil
	}
	return string(c.state), nil
}

func (c *call) executionContext(ctx context.Context) (string, error) {
	return encoded(change.From(ctx).Execution)
}

func (c *call) now(context.Context) (string, error) { return clock.Offset(time.Now()), nil }

func (c *call) log(ctx context.Context, level, message string) (nothing, error) {
	levels := map[string]slog.Level{"error": slog.LevelError, "warn": slog.LevelWarn, "debug": slog.LevelDebug}
	slog.Log(ctx, levels[level], message, "plugin", c.plugin.Key)
	return nothing{}, nil
}

func (c *call) setAuditReason(_ context.Context, reason *string) (nothing, error) {
	c.reason = tidied(reason)
	return nothing{}, nil
}

func (c *call) listUsers(ctx context.Context, written string) (string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return "", err
	}
	if scope.IsSystem() && scope.Plugin() == "" {
		return "", fault.New(fault.Forbidden, "plugin_directory_unavailable", "the directory needs a signed-in actor or the plugin installer")
	}
	var wanted store.UserQuery
	if tidied(&written) != nil {
		if err := payload.Decode([]byte(written), &wanted); err != nil {
			return "", invalid("invalid user query: %s", err)
		}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := store.Users(ctx, db, &wanted)
	if err != nil {
		return "", err
	}
	return encoded(found)
}

func (c *call) listRoles(ctx context.Context) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := store.Roles(ctx, db)
	if err != nil {
		return "", err
	}
	return encoded(filled(found))
}

func (c *call) listTeams(ctx context.Context) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := store.Teams(ctx, db)
	if err != nil {
		return "", err
	}
	return encoded(filled(found))
}

func (c *call) organization(ctx context.Context) (string, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return "", err
	}
	if profile == nil {
		return "", fault.New(fault.NotFound, "organization_not_installed", "the organization is not installed yet")
	}
	configuration, err := organization.Configuration(ctx)
	if err != nil {
		return "", err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return "", err
	}
	return encoded(map[string]any{
		"name": profile.Name, "locale": profile.Locale, "time_zone": profile.Timezone, "today": time.Now().In(zone).Format(time.DateOnly),
		"currency": profile.Currency, "primary_color": profile.PrimaryColor,
		"public_base_url": configuration.BaseURL(), "app_base_url": configuration.AppBaseURL(),
	})
}

func SecretKey(plugin string, setting *manifest.Setting) secrets.Key {
	owners := map[string]string{manifest.SigningIdentity: "plugin_signing", manifest.HTTPCredential: "plugin_http", manifest.TLSIdentity: "plugin_tls"}
	owner, special := owners[setting.Kind]
	if !special {
		owner = SecretOwner
	}
	return secrets.Key{OwnerType: owner, OwnerID: plugin, Name: setting.Key}
}

const SecretOwner = "plugin"

func (c *call) secret(ctx context.Context, key string) (*string, error) {
	setting := c.plugin.Manifest.Setting(key)
	if setting == nil || setting.Kind != manifest.SecretSetting {
		return nil, fault.Newf(fault.NotFound, "plugin_secret_not_declared", "the plugin does not declare a secret setting %s", key)
	}
	return secrets.Reveal(ctx, SecretKey(c.plugin.Key, setting))
}

type definedOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type definedField struct {
	ID      string          `json:"id"`
	Key     string          `json:"key"`
	Label   string          `json:"label"`
	Type    string          `json:"field_type"`
	Options []definedOption `json:"options"`
}

func defineField(ctx context.Context, plugin, kind, written string) (string, error) {
	parsed, err := parse(written)
	if err != nil {
		return "", err
	}
	given, _ := parsed.(map[string]any)
	searchable, _ := given["searchable"].(bool)
	config, configured := given["config"]
	if !configured {
		config = map[string]any{}
	}
	request := settings.CreateRequest{
		Key: textIn(given, "key"), Label: textIn(given, "label"), Type: textIn(given, "field_type"), Searchable: searchable, Config: config,
	}
	options, _ := given["options"].([]any)
	for _, option := range options {
		known, _ := option.(map[string]any)
		request.Options = append(request.Options, settings.OptionRequest{Value: optionalIn(known, "value"), Label: textIn(known, "label"), Color: optionalIn(known, "color")})
	}
	view, err := settings.DefineForPlugin(ctx, plugin, kind, request)
	if err != nil {
		return "", err
	}
	defined := definedField{ID: view.ID, Key: view.Key, Label: view.Label, Type: view.Type, Options: []definedOption{}}
	for _, option := range view.Options {
		defined.Options = append(defined.Options, definedOption{option.Value, option.Label})
	}
	return encoded(defined)
}

func textIn(given map[string]any, key string) string {
	text, _ := given[key].(string)
	return text
}

func optionalIn(given map[string]any, key string) *string {
	if text, ok := given[key].(string); ok {
		return &text
	}
	return nil
}
