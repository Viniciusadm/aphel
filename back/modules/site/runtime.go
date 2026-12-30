package site

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"slices"
	"strings"
	"sync"

	"aphel/contracts/site"
	"aphel/module"
	"aphel/sitepack"
	"aphel/tenant"

	minijinja "github.com/mitsuhiko/minijinja/minijinja-go/v3"
)

const (
	frameOrigins = "https://www.google.com https://www.youtube-nocookie.com https://player.vimeo.com https://docs.google.com https://form.typeform.com https://tally.so https://form.jotform.com https://calendly.com"
	importMap    = `{"imports":{"react":"/_aphel/shared/react.js","react/jsx-runtime":"/_aphel/shared/jsx-runtime.js","react-dom":"/_aphel/shared/react-dom.js","react-dom/client":"/_aphel/shared/react-dom-client.js","@aphel/ui":"/_aphel/shared/ui.js","@aphel/portal-ui":"/_aphel/shared/portal-ui.js"}}`
)

type route struct {
	owner   string
	page    site.Page
	pattern sitepack.Path
}

type menuCandidate struct {
	item site.MenuItem
	path string
}

type themeInfo struct {
	Key         string  `json:"key"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

type exposed struct {
	owner string
	*site.Exposure
}

type namedStyles struct {
	name   string
	styles object
}

type siteRuntime struct {
	revision        string
	routes          []*route
	prefixed        []*route
	names           map[string]string
	exposures       []exposed
	environment     *minijinja.Environment
	themes          []themeInfo
	theme           string
	csp             map[string]site.CSP
	appearance      site.Appearance
	usesCustomers   bool
	accountLinks    []menuCandidate
	designs         map[string]object
	themeDesigns    map[string]object
	blocks          []any
	styles          map[string]string
	themeStyles     object
	themeVariations map[string]namedStyles
}

func (s *siteRuntime) ownerName(owner string) string {
	if name, known := s.names[owner]; known {
		return name
	}
	return owner
}

func (s *siteRuntime) exposureWhere(accept func(*exposed) bool) *site.Exposure {
	for index := range s.exposures {
		if accept(&s.exposures[index]) {
			return s.exposures[index].Exposure
		}
	}
	return nil
}

func (s *siteRuntime) imageExposure(entity string) *site.Exposure {
	return s.exposureWhere(func(one *exposed) bool { return one.Entity == entity && one.Images })
}

func (s *siteRuntime) entityExposure(entity string) *site.Exposure {
	return s.exposureWhere(func(one *exposed) bool { return one.Entity == entity })
}

func (s *siteRuntime) exposure(owner, entity string) *site.Exposure {
	return s.exposureWhere(func(one *exposed) bool { return one.owner == owner && one.Entity == entity })
}

func (s *siteRuntime) everyRoute() []*route { return slices.Concat(s.routes, s.prefixed) }

func (s *siteRuntime) match(path string) (*route, map[string]string) {
	for _, known := range s.routes {
		if parameters, matches := known.pattern.Match(path); matches {
			return known, parameters
		}
	}
	return nil, nil
}

var importMapHash = sync.OnceValue(func() string {
	digest := sha256.Sum256([]byte(importMap))
	return "'sha256-" + base64.StdEncoding.EncodeToString(digest[:]) + "'"
})

func (s *siteRuntime) securityPolicy(owner string) string {
	var extras []site.CSP
	for _, key := range []string{owner, s.theme} {
		if extra, known := s.csp[key]; known {
			extras = append(extras, extra)
		}
	}
	sources := func(pick func(*site.CSP) []string, base ...string) string {
		for index := range extras {
			for _, source := range pick(&extras[index]) {
				if !slices.Contains(base, source) {
					base = append(base, source)
				}
			}
		}
		return strings.Join(base, " ")
	}
	return "default-src 'self'; script-src " + sources(func(csp *site.CSP) []string { return csp.Script }, "'self'", importMapHash()) +
		"; style-src " + sources(func(csp *site.CSP) []string { return csp.Style }, "'self'", "'unsafe-inline'") +
		"; img-src 'self' data: https:; font-src " + sources(func(csp *site.CSP) []string { return csp.Font }, "'self'") +
		"; connect-src " + sources(func(csp *site.CSP) []string { return csp.Connect }, "'self'") +
		"; frame-src " + sources(func(csp *site.CSP) []string { return csp.Frame }, "'self'", frameOrigins) +
		"; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'self'"
}

type runtimeCache struct {
	sync.Mutex
	current *siteRuntime
}

var runtimes = tenant.NewLocal(func() *runtimeCache { return new(runtimeCache) })

func bundled(ctx context.Context) ([]site.Bundle, error) {
	sources, err := module.Extensions[site.Content](ctx)
	if err != nil {
		return nil, err
	}
	var bundles []site.Bundle
	for _, source := range sources {
		found, err := source.Bundles(ctx)
		if err != nil {
			return nil, err
		}
		bundles = append(bundles, found...)
	}
	slices.SortStableFunc(bundles, func(left, right site.Bundle) int { return strings.Compare(left.Owner, right.Owner) })
	return bundles, nil
}

func runtimeWith(ctx context.Context, theme string) (*siteRuntime, error) {
	bundles, err := bundled(ctx)
	if err != nil {
		return nil, err
	}
	revisions := make([]string, len(bundles))
	for index := range bundles {
		revisions[index] = bundles[index].Owner + "@" + bundles[index].Revision
	}
	revision := strings.Join(revisions, ",") + "|theme=" + theme
	cache, err := tenant.Hold(ctx, runtimes, func(known *runtimeCache) bool { return known.current != nil && known.current.revision == revision })
	if err != nil {
		return nil, err
	}
	defer cache.Unlock()
	if cache.current != nil && cache.current.revision == revision {
		return cache.current, nil
	}
	installed := slices.ContainsFunc(bundles, func(bundle site.Bundle) bool { return bundle.Owner == theme && bundle.Theme != nil })
	if !installed {
		theme = ""
	}
	cache.current = newBuilder(ctx, revision, theme).build(bundles)
	return cache.current, nil
}

func activeTheme(ctx context.Context) (string, error) {
	_, settings, err := settingsOf(ctx)
	if err != nil {
		return "", err
	}
	theme := ""
	if settings.Theme != nil {
		theme = *settings.Theme
	}
	record, err := publishedAppearance(ctx)
	if err != nil || record == nil {
		return theme, err
	}
	if selected, chosen := at(record.values, "theme").(string); chosen {
		theme = selected
	}
	return theme, nil
}

func activeRuntime(ctx context.Context) (*siteRuntime, error) {
	theme, err := activeTheme(ctx)
	if err != nil {
		return nil, err
	}
	return runtimeWith(ctx, theme)
}
