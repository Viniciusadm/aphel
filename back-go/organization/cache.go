package organization

import (
	"context"
	"log/slog"
	"reflect"
	"sync"
	"time"

	"aphel/database"
	"aphel/fault"
	"aphel/secrets"
	"aphel/storage"
	"aphel/tenant"
)

const configLifetime = 5 * time.Second

type configCache struct {
	sync.Mutex
	current *Config
	loaded  time.Time

	storage storage.Storage
	checked *Config
	opened  source
}

type source struct {
	settings storage.Settings
	secret   *string
}

func (c *configCache) usable() bool {
	return c.current != nil && time.Since(c.loaded) < configLifetime
}

func (c *configCache) opens() bool { return c.usable() && c.checked == c.current }

var configs = tenant.NewLocal(func() *configCache { return &configCache{} })

func Configuration(ctx context.Context) (*Config, error) {
	cached, err := tenant.Hold(ctx, configs, (*configCache).usable)
	if err != nil {
		return nil, err
	}
	defer cached.Unlock()
	return cached.configuration(ctx)
}

func (c *configCache) configuration(ctx context.Context) (*Config, error) {
	if c.usable() {
		return c.current, nil
	}
	loaded, err := loadConfig(ctx)
	if err != nil && c.current != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "failed to refresh the organization settings", "error", err)
		loaded, err = c.current, nil
	}
	if err != nil {
		return nil, err
	}
	c.current, c.loaded = loaded, time.Now()
	return loaded, nil
}

func ConfigurationChanged(ctx context.Context) {
	if cached, err := configs.In(ctx); err == nil {
		cached.Lock()
		cached.loaded, cached.checked = time.Time{}, nil
		cached.Unlock()
	}
}

func SecureCookies(ctx context.Context) (bool, error) {
	config, err := Configuration(ctx)
	if err != nil {
		return false, err
	}
	return config.SecureCookies(), nil
}

type storedConfig struct {
	written []byte
	profile Profile
}

func loadConfig(ctx context.Context) (*Config, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := database.First(ctx, db, func(row database.Row) (found storedConfig, err error) {
		err = found.profile.scan(row, &found.written)
		return found, err
	}, "SELECT "+profileColumns+", JSON_EXTRACT(settings, '$.configuration') FROM organization_settings WHERE id = 1")
	if err != nil {
		return nil, err
	}
	if stored == nil {
		config := defaults()
		config.Profile.Brand = config.Profile.brand()
		return &config, nil
	}
	config, err := parseConfig(ctx, stored.written)
	if err != nil {
		return nil, err
	}
	config.Profile = stored.profile
	return config, nil
}

var StorageSecret = secrets.Organization("storage_secret_access_key")

func Storage(ctx context.Context) (storage.Storage, error) {
	current, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	whole, err := installedStorage(ctx)
	if err != nil || current.Slug == "" {
		return whole, err
	}
	return storage.Within(current.Slug, whole), nil
}

func installedStorage(ctx context.Context) (storage.Storage, error) {
	cached, err := tenant.Hold(ctx, configs, (*configCache).opens)
	if err != nil {
		return nil, err
	}
	defer cached.Unlock()
	config, err := cached.configuration(ctx)
	if err != nil {
		return nil, err
	}
	if cached.checked == config {
		return cached.storage, nil
	}
	wanted := source{settings: config.Storage}
	if config.Storage.Driver == storage.S3 {
		if wanted.secret, err = secrets.Reveal(ctx, StorageSecret); err != nil {
			return nil, err
		}
	}
	if cached.storage == nil || !reflect.DeepEqual(cached.opened, wanted) {
		opened, err := storage.New(wanted.settings, wanted.secret)
		if err != nil {
			return nil, err
		}
		cached.storage, cached.opened = opened, wanted
	}
	cached.checked = config
	return cached.storage, nil
}

const configColumn = "SELECT JSON_EXTRACT(settings, '$.configuration') FROM organization_settings WHERE id = 1"

func Stored(ctx context.Context, q database.Querier, lock string) (*Config, error) {
	written, err := database.First(ctx, q, database.Value[[]byte], configColumn+lock)
	if err != nil {
		return nil, err
	}
	if written == nil {
		return nil, fault.New(fault.NotFound, "", "the organization is not installed")
	}
	return parseConfig(ctx, *written)
}

func (c *Config) Save(ctx context.Context, tx *database.Tx) error {
	written, err := database.JSON(c)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "UPDATE organization_settings SET settings = JSON_SET(settings, '$.configuration', CAST(? AS JSON)), updated_at = CURRENT_TIMESTAMP(6) WHERE id = 1", written)
	return err
}
