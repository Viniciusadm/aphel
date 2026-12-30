package messaging

import (
	"context"
	"strings"

	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/module"
	"aphel/secrets"
)

func secretPrefix(channelID string) string { return "channel:" + channelID + ":" }

func (c *channel) secretKey(name string) secrets.Key {
	return module.SecretKey(moduleKey, secretPrefix(c.id)+name)
}

func secretNames(provider *messaging.Channel, required bool) []string {
	if provider == nil {
		return nil
	}
	var names []string
	for _, secret := range provider.Definition.Secrets {
		if secret.Required || !required {
			names = append(names, secret.Key)
		}
	}
	return names
}

func (c *channel) connection(ctx context.Context) (*messaging.Connection, error) {
	found := &messaging.Connection{ChannelID: c.id, Config: c.config, Credentials: messaging.Credentials{}}
	for _, name := range secretNames(c.compiled, false) {
		value, err := secrets.Reveal(ctx, c.secretKey(name))
		if err != nil {
			return nil, err
		}
		if value != nil {
			found.Credentials[name] = *value
		}
	}
	return found, nil
}

func configuredSecrets(ctx context.Context, found ...*channel) (map[string]map[string]bool, error) {
	stored, err := secrets.Configured(ctx, module.SecretKey(moduleKey, "").OwnerType, moduleKey)
	if err != nil {
		return nil, err
	}
	kept := map[string]bool{}
	for _, key := range stored {
		kept[key.Name] = true
	}
	configured := map[string]map[string]bool{}
	for _, one := range found {
		configured[one.id] = map[string]bool{}
		for _, name := range secretNames(one.compiled, false) {
			configured[one.id][name] = kept[secretPrefix(one.id)+name]
		}
	}
	return configured, nil
}

func forgetCredentials(ctx context.Context, tx *database.Tx) error {
	stored, err := secrets.Configured(ctx, module.SecretKey(moduleKey, "").OwnerType, moduleKey)
	if err != nil {
		return err
	}
	for _, key := range stored {
		if !strings.HasPrefix(key.Name, "channel:") {
			continue
		}
		if err := secrets.Remove(ctx, tx, key); err != nil {
			return err
		}
	}
	return nil
}

func (c *channel) forgetCredentials(ctx context.Context, tx *database.Tx) error {
	for _, name := range secretNames(c.compiled, false) {
		if err := secrets.Remove(ctx, tx, c.secretKey(name)); err != nil {
			return err
		}
	}
	return nil
}
