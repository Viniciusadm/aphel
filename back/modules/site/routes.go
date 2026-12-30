package site

import (
	"context"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/contracts/people"
	"aphel/contracts/site"
	"aphel/httpapi"
	"aphel/organization"
)

const (
	lookupTime = 3 * time.Second
	mostScopes = 100
)

func needing(permission access.Permission) httpapi.Guard {
	return func(next httpapi.Handler) httpapi.Handler {
		return func(w http.ResponseWriter, r *http.Request) error {
			if err := access.Require(r.Context(), permission); err != nil {
				return err
			}
			return next(w, r)
		}
	}
}

func inRuntime[T any](read func(*siteRuntime, context.Context) (T, error)) httpapi.Handler {
	return answered(func(ctx context.Context) (none T, err error) {
		runtime, err := activeRuntime(ctx)
		if err != nil {
			return none, err
		}
		return read(runtime, ctx)
	})
}

func routes(r *httpapi.Group) {
	r.Get("/site", managed(answered(overview)))
	r.Get("/site/status", managed(inRuntime((*siteRuntime).status)))
	r.Get("/site/domain-check", managed(answered(checkDomains)))
	r.Put("/site/home", managed(structured(setHome)))
	r.Put("/site/menu", managed(structured(setMenuTarget)))
	r.Put("/site/navigation", managed(structured(setNavigation)))
	r.Get("/site/targets", inRuntime((*siteRuntime).targets))
	r.Get("/site/embeds", answered(embedSources))
	r.Get("/site/collections", answered(collections))
	r.Get("/site/languages", answered(shownLanguages))
	r.Get("/site/structure", answered(func(ctx context.Context) (*structure, error) {
		_, settings, err := settingsOf(ctx)
		if err != nil {
			return nil, err
		}
		return structureOf(settings), nil
	}))
	redirectRoutes(r)
	previewRoutes(r)
	appearanceRoutes(r)
	designRoutes(r)
}

func managed(next httpapi.Handler) httpapi.Handler { return needing(access.SettingsManage)(next) }

func answered[T any](read func(context.Context) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(read(remembering(r.Context())))
	}
}

func structured[T any](change func(context.Context, *SiteSettings, *T) error) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[T](w, r)
		if err != nil {
			return err
		}
		ctx := remembering(r.Context())
		_, settings, err := settingsOf(ctx)
		if err != nil {
			return err
		}
		if err := change(ctx, settings, &input); err != nil {
			return err
		}
		if err := saveSettings(ctx, settings); err != nil {
			return err
		}
		return httpapi.Answer(w, http.StatusOK, structureOf(settings))
	}
}

type siteOverview struct {
	BaseURL           string      `json:"base_url"`
	Themes            []themeInfo `json:"themes"`
	ActiveTheme       *string     `json:"active_theme"`
	Pages             int         `json:"pages"`
	CustomersRequired bool        `json:"customers_required"`
	DefaultLanguage   string      `json:"default_language"`
	Available         []string    `json:"available_languages"`
	People            bool        `json:"people_available"`
}

func usualLanguage(ctx context.Context) (string, error) {
	profile, err := organization.Find(ctx)
	if err != nil || profile == nil {
		return "", err
	}
	return profile.Locale, nil
}

func overview(ctx context.Context) (*siteOverview, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	runtime, err := activeRuntime(ctx)
	if err != nil {
		return nil, err
	}
	found := &siteOverview{
		BaseURL: config.SiteBaseURL(), Themes: runtime.themes, Pages: len(runtime.routes), CustomersRequired: runtime.usesCustomers, Available: []string{},
	}
	if runtime.theme != "" {
		found.ActiveTheme = &runtime.theme
	}
	if found.DefaultLanguage, err = usualLanguage(ctx); err != nil {
		return nil, err
	}
	for _, code := range siteLanguages {
		if !strings.EqualFold(code, found.DefaultLanguage) {
			found.Available = append(found.Available, code)
		}
	}
	found.People, err = enabled(ctx, people.Key)
	return found, err
}

type domainCheck struct {
	Host      string   `json:"host"`
	Resolves  bool     `json:"resolves"`
	Addresses []string `json:"addresses"`
}

func checkDomains(ctx context.Context) ([]domainCheck, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	hosts := config.Mounts.Site.RedirectHosts
	if own := config.Mounts.Site.Host; own != nil {
		hosts = append([]string{*own}, hosts...)
	}
	checks := make([]domainCheck, len(hosts))
	for index, host := range hosts {
		name, _, _ := strings.Cut(host, ":")
		checks[index] = domainCheck{Host: host, Addresses: addressesOf(ctx, name)}
		checks[index].Resolves = len(checks[index].Addresses) > 0
	}
	return checks, nil
}

func addressesOf(ctx context.Context, host string) []string {
	ctx, cancel := context.WithTimeout(ctx, lookupTime)
	defer cancel()
	found, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	addresses := []string{}
	if err != nil {
		return addresses
	}
	for _, one := range found {
		addresses = append(addresses, one.IP.String())
	}
	slices.Sort(addresses)
	return slices.Compact(addresses)
}

type shownLanguage struct {
	Code    string `json:"code"`
	Prefix  string `json:"prefix"`
	Default bool   `json:"default"`
}

func shownLanguages(ctx context.Context) ([]shownLanguage, error) {
	usual, err := usualLanguage(ctx)
	if err != nil {
		return nil, err
	}
	_, settings, err := settingsOf(ctx)
	if err != nil {
		return nil, err
	}
	shown := []shownLanguage{{Code: usual, Default: true}}
	for _, code := range settings.Languages {
		if !strings.EqualFold(code, usual) {
			shown = append(shown, shownLanguage{Code: code, Prefix: "/" + languageSlug(code)})
		}
	}
	return shown, nil
}

func (s *siteRuntime) installed(theme string) bool {
	return slices.ContainsFunc(s.themes, func(known themeInfo) bool { return known.Key == theme })
}

type embedSource struct {
	Kind    string             `json:"kind"`
	Options []site.EmbedOption `json:"options"`
}
