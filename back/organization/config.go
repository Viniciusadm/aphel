package organization

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"strings"
	"time"

	"aphel/module"
	"aphel/storage"
)

const (
	defaultBaseURL = "http://localhost:5173"
	megabyte       = 1 << 20
)

type Config struct {
	PublicBaseURL *string          `json:"public_base_url"`
	MaxUploadMB   uint64           `json:"max_upload_mb"`
	Storage       storage.Settings `json:"storage"`
	Mail          Mail             `json:"mail"`
	Tokens        TokenLimits      `json:"api_tokens"`
	Mounts        Mounts           `json:"mounts"`
	Extensions    map[string]any   `json:"-"`
	Profile       Profile          `json:"-"`
}

type Mail struct {
	Host     *string `json:"host"`
	Port     uint16  `json:"port"`
	From     *string `json:"from"`
	Username *string `json:"username"`
	Security string  `json:"security"`
}

type TokenLimits struct {
	Limit  uint32 `json:"limit"`
	Window uint64 `json:"window_secs"`
}

type ConfigExtension interface {
	Default() (key string, value any)
	Check(values map[string]any) []Violation
}

var ownMembers = []string{"public_base_url", "max_upload_mb", "storage", "mail", "api_tokens", "mounts"}

func DefaultMail() Mail { return Mail{Port: 587, Security: "starttls"} }

func defaults() Config {
	return Config{
		MaxUploadMB: 25,
		Storage:     storage.Defaults(),
		Mail:        DefaultMail(),
		Tokens:      TokenLimits{Limit: 600, Window: 60},
		Mounts:      Mounts{App: AppMount{BasePath: "/"}, Site: SiteMount{BasePath: "/s", RedirectHosts: []string{}}},
		Extensions:  map[string]any{},
	}
}

func Defaults(ctx context.Context) (*Config, error) {
	config := defaults()
	return &config, config.complete(ctx)
}

func (c *Config) complete(ctx context.Context) error {
	extensions, err := module.Extensions[ConfigExtension](ctx)
	for _, extension := range extensions {
		key, value := extension.Default()
		if _, written := c.Extensions[key]; !written {
			c.Extensions[key] = value
		}
	}
	return err
}

func (c *Config) Completed(ctx context.Context) (*Config, error) {
	completed := c.Clone()
	return completed, completed.complete(ctx)
}

func (c *Config) Clone() *Config {
	copied := *c
	copied.Extensions = maps.Clone(c.Extensions)
	return &copied
}

func parseConfig(ctx context.Context, stored []byte) (*Config, error) {
	if len(stored) == 0 || bytes.Equal(bytes.TrimSpace(stored), []byte("null")) {
		return Defaults(ctx)
	}
	config := defaults()
	reader := json.NewDecoder(bytes.NewReader(stored))
	reader.UseNumber()
	if err := errors.Join(json.Unmarshal(stored, &config), reader.Decode(&config.Extensions)); err != nil {
		slog.WarnContext(ctx, "invalid organization settings; using the defaults", "error", err)
		return Defaults(ctx)
	}
	for _, name := range ownMembers {
		delete(config.Extensions, name)
	}
	return &config, nil
}

func (c Config) MarshalJSON() ([]byte, error) {
	type plain Config
	own, err := json.Marshal(plain(c))
	if err != nil || len(c.Extensions) == 0 {
		return own, err
	}
	extensions, err := json.Marshal(c.Extensions)
	if err != nil {
		return nil, err
	}
	return JoinObjects(own, extensions), nil
}

func JoinObjects(first, second []byte) []byte {
	if len(second) <= len("{}") {
		return first
	}
	return append(append(bytes.TrimSuffix(first, []byte("}")), ','), second[1:]...)
}

func Extension[T any](c *Config, key string, target *T) error {
	written, err := json.Marshal(c.Extensions[key])
	if err != nil || bytes.Equal(written, []byte("null")) {
		return err
	}
	return json.Unmarshal(written, target)
}

func (c *Config) BaseURL() string {
	if c.PublicBaseURL == nil {
		return defaultBaseURL
	}
	return *c.PublicBaseURL
}

func (c *Config) AppPrefix() string { return prefixOf(c.Mounts.App.BasePath) }

func (c *Config) AppBaseURL() string { return strings.TrimRight(c.BaseURL(), "/") + c.AppPrefix() }

func (c *Config) AppLink(path string) string { return c.AppBaseURL() + path }

func (c *Config) SiteBaseURL() string {
	site := c.Mounts.Site
	if site.Host == nil {
		return strings.TrimRight(c.BaseURL(), "/") + site.Prefix()
	}
	scheme := "http"
	if c.SecureCookies() {
		scheme = "https"
	}
	return scheme + "://" + *site.Host + site.Prefix()
}

func (c *Config) SecureCookies() bool { return strings.HasPrefix(c.BaseURL(), "https://") }

func (c *Config) MaxUpload() int64 { return int64(min(c.MaxUploadMB, largestUpload)) * megabyte }

func (l TokenLimits) Every() time.Duration {
	return time.Duration(min(l.Window, longestWindow)) * time.Second
}

func (p *Profile) ThemeColor() string {
	if p.PrimaryColor == nil {
		return DefaultColor
	}
	return cmp.Or(*p.PrimaryColor, DefaultColor)
}
