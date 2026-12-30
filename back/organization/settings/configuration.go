package settings

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/mail"
	"aphel/module"
	"aphel/organization"
	"aphel/payload"
	"aphel/secrets"
	"aphel/storage"
	"aphel/tenant"
	"aphel/webapp"
)

const (
	EventSettings = "organization.settings_updated"

	defaultSitePath = "/s"
	rootPath        = "/"
)

type storageBody struct {
	Driver         storageDriver `json:"driver"`
	Path           *string       `json:"path"`
	Bucket         *string       `json:"bucket"`
	Region         *string       `json:"region"`
	Endpoint       *string       `json:"endpoint"`
	AccessKeyID    *string       `json:"access_key_id"`
	AllowHTTP      bool          `json:"allow_http,default"`
	ForcePathStyle *bool         `json:"force_path_style"`
}

type storageDriver string

func (storageDriver) Choices() []string { return []string{storage.Local, storage.S3} }

type mailBody struct {
	Host     *string `json:"host"`
	Port     *uint16 `json:"port"`
	From     *string `json:"from"`
	Username *string `json:"username"`
	Security *string `json:"security"`
}

type tokensBody struct {
	Limit  uint32 `json:"limit"`
	Window uint64 `json:"window_secs"`
}

type configUpdate struct {
	PublicBaseURL *string                  `json:"public_base_url"`
	AppPath       *string                  `json:"app_base_path"`
	SitePath      *string                  `json:"site_base_path"`
	SiteHost      payload.Optional[string] `json:"site_host"`
	RedirectHosts *[]string                `json:"site_redirect_hosts"`
	MaxUploadMB   *uint64                  `json:"max_upload_mb"`
	Storage       *storageBody             `json:"storage"`
	StorageSecret payload.Optional[string] `json:"storage_secret_access_key"`
	Tokens        *tokensBody              `json:"api_tokens"`
	Mail          *mailBody                `json:"mail"`
	MailPassword  payload.Optional[string] `json:"mail_password"`
	Extensions    payload.Rest
}

type view struct {
	PublicBaseURL    *string                  `json:"public_base_url"`
	EffectiveBaseURL string                   `json:"effective_public_base_url"`
	AppPath          string                   `json:"app_base_path"`
	AppBaseURL       string                   `json:"app_base_url"`
	SitePath         string                   `json:"site_base_path"`
	SiteHost         *string                  `json:"site_host"`
	RedirectHosts    []string                 `json:"site_redirect_hosts"`
	SiteBaseURL      string                   `json:"site_base_url"`
	SiteAvailable    bool                     `json:"site_available"`
	SecureCookies    bool                     `json:"secure_cookies"`
	MaxUploadMB      uint64                   `json:"max_upload_mb"`
	Storage          storageBody              `json:"storage"`
	StorageSecret    bool                     `json:"storage_secret_configured"`
	Tokens           organization.TokenLimits `json:"api_tokens"`
	MailConfigured   bool                     `json:"mail_configured"`
	Mail             organization.Mail        `json:"mail"`
	MailSecret       bool                     `json:"mail_secret_configured"`
	extensions       map[string]any
}

func (v view) MarshalJSON() ([]byte, error) {
	type plain view
	own, err := payload.Encode(plain(v))
	if err != nil {
		return nil, err
	}
	extensions, err := json.Marshal(v.extensions)
	return organization.JoinObjects(own, extensions), err
}

func (b *storageBody) settings() storage.Settings {
	text := func(value *string) string {
		if value = trimmed(value, asWritten); value == nil {
			return ""
		}
		return *value
	}
	if b.Driver == storage.Local {
		return storage.Settings{Driver: storage.Local, Path: text(b.Path)}
	}
	return storage.Settings{
		Driver:         storage.S3,
		Bucket:         text(b.Bucket),
		Region:         text(b.Region),
		Endpoint:       trimmed(b.Endpoint, asWritten),
		AccessKeyID:    trimmed(b.AccessKeyID, asWritten),
		AllowHTTP:      b.AllowHTTP,
		ForcePathStyle: b.ForcePathStyle == nil || *b.ForcePathStyle,
	}
}

func shownStorage(kept storage.Settings) storageBody {
	always := true
	if kept.Driver == storage.Local {
		return storageBody{Driver: storage.Local, Path: &kept.Path, ForcePathStyle: &always}
	}
	return storageBody{
		Driver: storage.S3, Bucket: &kept.Bucket, Region: &kept.Region, Endpoint: kept.Endpoint,
		AccessKeyID: kept.AccessKeyID, AllowHTTP: kept.AllowHTTP, ForcePathStyle: &kept.ForcePathStyle,
	}
}

func show(ctx context.Context, config *organization.Config) (*view, error) {
	config, err := config.Completed(ctx)
	if err != nil {
		return nil, err
	}
	kept, err := secrets.Configured(ctx, organization.StorageSecret.OwnerType, organization.StorageSecret.OwnerID)
	if err != nil {
		return nil, err
	}
	mailing, err := mail.Configured(ctx)
	if err != nil {
		return nil, err
	}
	sites, err := module.Extensions[webapp.Site](ctx)
	if err != nil {
		return nil, err
	}
	site := config.Mounts.Site
	return &view{
		PublicBaseURL:    config.PublicBaseURL,
		EffectiveBaseURL: config.BaseURL(),
		AppPath:          config.Mounts.App.BasePath,
		AppBaseURL:       config.AppBaseURL(),
		SitePath:         site.BasePath,
		SiteHost:         site.Host,
		RedirectHosts:    append([]string{}, site.RedirectHosts...),
		SiteBaseURL:      config.SiteBaseURL(),
		SiteAvailable:    len(sites) > 0,
		SecureCookies:    config.SecureCookies(),
		MaxUploadMB:      config.MaxUploadMB,
		Storage:          shownStorage(config.Storage),
		StorageSecret:    slices.Contains(kept, organization.StorageSecret),
		Tokens:           config.Tokens,
		MailConfigured:   mailing,
		Mail:             config.Mail,
		MailSecret:       slices.Contains(kept, mail.PasswordKey),
		extensions:       config.Extensions,
	}, nil
}

func current(ctx context.Context) (*view, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := organization.Stored(ctx, db, "")
	if err != nil {
		return nil, err
	}
	return show(ctx, stored)
}

func update(ctx context.Context, wanted configUpdate) (*organization.Config, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var next *organization.Config
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		stored, err := organization.Stored(ctx, tx, " FOR UPDATE")
		if err != nil {
			return err
		}
		if next, err = wanted.over(ctx, stored); err != nil {
			return err
		}
		return wanted.save(ctx, tx, stored, next)
	})
	if err == nil {
		organization.ConfigurationChanged(ctx)
	}
	return next, err
}

func (u *configUpdate) over(ctx context.Context, stored *organization.Config) (*organization.Config, error) {
	next := stored.Clone()
	u.mounts(next)
	if !next.Mounts.Equal(stored.Mounts) {
		if err := access.Require(ctx, access.SystemManage); err != nil {
			return nil, err
		}
	}
	if u.PublicBaseURL != nil {
		address := organization.TidyBaseURL(*u.PublicBaseURL)
		next.PublicBaseURL = &address
	}
	if u.MaxUploadMB != nil {
		next.MaxUploadMB = *u.MaxUploadMB
	}
	if u.Storage != nil {
		next.Storage = u.Storage.settings()
	}
	if u.Tokens != nil {
		next.Tokens = organization.TokenLimits(*u.Tokens)
	}
	if u.Mail != nil {
		next.Mail = u.Mail.settings()
	}
	maps.Copy(next.Extensions, u.Extensions)
	problems, err := next.Check(ctx)
	if err != nil {
		return nil, err
	}
	return next, problems.Failure(invalidSettings)
}

func (u *configUpdate) mounts(next *organization.Config) {
	site := &next.Mounts.Site
	if u.AppPath != nil {
		next.Mounts.App.BasePath = organization.TidyPath(*u.AppPath)
	}
	if u.SitePath != nil {
		site.BasePath = organization.TidyPath(*u.SitePath)
	}
	if u.SiteHost.Set {
		site.Host = trimmed(u.SiteHost.Value, organization.TidyHost)
	}
	if u.RedirectHosts != nil {
		site.RedirectHosts = []string{}
		for _, host := range *u.RedirectHosts {
			host = organization.TidyHost(host)
			if host != "" && !slices.Contains(site.RedirectHosts, host) {
				site.RedirectHosts = append(site.RedirectHosts, host)
			}
		}
	}
	if site.Host == nil {
		site.RedirectHosts = []string{}
	}
}

func (b *mailBody) settings() organization.Mail {
	settings := organization.DefaultMail()
	settings.Host, settings.From, settings.Username = b.Host, b.From, b.Username
	if b.Port != nil {
		settings.Port = *b.Port
	}
	if b.Security != nil {
		settings.Security = *b.Security
	}
	return settings
}

func (u *configUpdate) save(ctx context.Context, tx *database.Tx, stored, next *organization.Config) error {
	changes, err := change.Between(stored, next)
	if err != nil {
		return err
	}
	for _, secret := range []struct {
		field  string
		key    secrets.Key
		wanted payload.Optional[string]
	}{
		{"storage.secret_access_key", organization.StorageSecret, u.StorageSecret},
		{"mail.password", mail.PasswordKey, u.MailPassword},
	} {
		if !secret.wanted.Set {
			continue
		}
		if err := keep(ctx, tx, secret.key, secret.wanted.Value); err != nil {
			return err
		}
		changes = append(changes, change.Redacted(secret.field))
	}
	if len(changes) == 0 {
		return nil
	}
	if err := next.Save(ctx, tx); err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: organization.Ref(),
		Type:   EventSettings,
		Payload: struct {
			Changed []string `json:"changed"`
		}{names(changes)},
		Changes: changes,
	})
}

func keep(ctx context.Context, tx *database.Tx, key secrets.Key, value *string) error {
	if value == nil || *value == "" {
		return secrets.Remove(ctx, tx, key)
	}
	return secrets.Store(ctx, tx, key, *value)
}

type storageTest struct {
	Storage storageBody `json:"storage"`
	Secret  *string     `json:"secret_access_key"`
}

type storageOutcome struct {
	OK      bool    `json:"ok"`
	Message *string `json:"message"`
}

func testStorage(ctx context.Context, wanted storageTest) (*storageOutcome, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	settings := wanted.Storage.settings()
	var problems fault.Problems
	settings.Check(&problems)
	if err := problems.Failure("invalid storage settings"); err != nil {
		return nil, err
	}
	secret := wanted.Secret
	if secret != nil && *secret == "" {
		secret = nil
	}
	if secret == nil && settings.Driver == storage.S3 {
		var err error
		if secret, err = secrets.Reveal(ctx, organization.StorageSecret); err != nil {
			return nil, err
		}
	}
	if err := storage.Probe(ctx, settings, secret); err != nil {
		message := fault.From(err).Message
		return &storageOutcome{Message: &message}, nil
	}
	return &storageOutcome{OK: true}, nil
}

func ResetAppPath(ctx context.Context) (string, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return "", err
	}
	root, wanted := rootPath, configUpdate{}
	wanted.AppPath = &root
	if site := config.Mounts.Site; site.Host == nil && strings.Trim(cmp.Or(site.BasePath, rootPath), "/") == "" {
		path := defaultSitePath
		wanted.SitePath = &path
	}
	saved, err := update(access.With(ctx, access.System()), wanted)
	if err != nil {
		return "", err
	}
	return saved.AppBaseURL(), nil
}

func SaveExtension(ctx context.Context, key string, value any) error {
	var plain any
	if err := payload.Convert(value, &plain); err != nil {
		return err
	}
	_, err := update(ctx, configUpdate{Extensions: payload.Rest{key: plain}})
	return err
}
