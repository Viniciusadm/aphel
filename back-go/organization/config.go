package organization

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"aphel/database"
	"aphel/tenant"
)

const (
	configLifetime = 30 * time.Second
	defaultBaseURL = "http://localhost:5173"
	megabyte       = 1 << 20
)

type Config struct {
	PublicBaseURL *string        `json:"public_base_url"`
	MaxUploadMB   int64          `json:"max_upload_mb"`
	Tokens        TokenLimits    `json:"api_tokens"`
	Mounts        Mounts         `json:"mounts"`
	Extensions    map[string]any `json:"-"`
}

type TokenLimits struct {
	Limit  int   `json:"limit"`
	Window int64 `json:"window_secs"`
}

type Mounts struct {
	App  AppMount  `json:"app"`
	Site SiteMount `json:"site"`
}

type AppMount struct {
	BasePath string `json:"base_path"`
}

type SiteMount struct {
	BasePath      string   `json:"base_path"`
	Host          *string  `json:"host"`
	RedirectHosts []string `json:"redirect_hosts"`
}

func defaults() Config {
	return Config{
		MaxUploadMB: 25,
		Tokens:      TokenLimits{Limit: 600, Window: 60},
		Mounts:      Mounts{App: AppMount{BasePath: "/"}, Site: SiteMount{BasePath: "/s"}},
	}
}

func (c *Config) BaseURL() string {
	if c.PublicBaseURL == nil {
		return defaultBaseURL
	}
	return *c.PublicBaseURL
}

func (c *Config) SecureCookies() bool { return strings.HasPrefix(c.BaseURL(), "https://") }

func (c *Config) MaxUpload() int64 { return c.MaxUploadMB * megabyte }

func (l TokenLimits) Every() time.Duration { return time.Duration(l.Window) * time.Second }

type configCache struct {
	mutex   sync.Mutex
	current *Config
	loaded  time.Time
}

var configs = tenant.NewLocal(func() *configCache { return &configCache{} })

func Configuration(ctx context.Context) (*Config, error) {
	cached, err := configs.In(ctx)
	if err != nil {
		return nil, err
	}
	cached.mutex.Lock()
	defer cached.mutex.Unlock()
	if cached.current != nil && time.Since(cached.loaded) < configLifetime {
		return cached.current, nil
	}
	loaded, err := loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	cached.current, cached.loaded = loaded, time.Now()
	return loaded, nil
}

func ConfigurationChanged(ctx context.Context) {
	if cached, err := configs.In(ctx); err == nil {
		cached.mutex.Lock()
		cached.current = nil
		cached.mutex.Unlock()
	}
}

func loadConfig(ctx context.Context) (*Config, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := database.First(ctx, db, database.Value[[]byte],
		"SELECT JSON_EXTRACT(settings, '$.configuration') FROM organization_settings WHERE id = 1")
	if err != nil {
		return nil, err
	}
	config := defaults()
	if stored == nil || len(*stored) == 0 {
		return &config, nil
	}
	err = errors.Join(json.Unmarshal(*stored, &config), json.Unmarshal(*stored, &config.Extensions))
	if err != nil {
		slog.WarnContext(ctx, "invalid organization settings; using the defaults", "error", err)
		config = defaults()
	}
	return &config, nil
}

func SecureCookies(ctx context.Context) (bool, error) {
	config, err := Configuration(ctx)
	if err != nil {
		return false, err
	}
	return config.SecureCookies(), nil
}
