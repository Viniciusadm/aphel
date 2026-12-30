package site

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aphel/change"
	"aphel/contracts/site"
	"aphel/limit"
	"aphel/organization"
	"aphel/webapp"
)

const (
	pageCaching  = "public, max-age=60, stale-while-revalidate=600"
	tooManyPages = "muitas páginas em sequência; aguarde um pouco e tente novamente"
)

var (
	pageRenders  = limit.Limiter{Scope: "site.render_per_address", Limit: 120, Window: time.Minute}
	accountRoots = []string{"conta", "account"}
)

type visit struct {
	w        http.ResponseWriter
	r        *http.Request
	ctx      context.Context
	config   *organization.Config
	settings *SiteSettings
	runtime  *siteRuntime
	mount    string
	full     string
	path     string
	language language
	accounts bool
	customer *site.Customer
	preview  *preview
}

type publicSite struct{}

func readable(method string) bool { return method == http.MethodGet || method == http.MethodHead }

func unavailable(w http.ResponseWriter, r *http.Request, problem string, err error) {
	slog.ErrorContext(r.Context(), problem, "error", err)
	w.WriteHeader(http.StatusServiceUnavailable)
}

func (publicSite) ServeReserved(w http.ResponseWriter, r *http.Request) {
	r = r.WithContext(remembering(r.Context()))
	path := r.URL.EscapedPath()
	if rest, api := strings.CutPrefix(path, "/api/"); api {
		serveAPI(w, r, rest)
		return
	}
	if !readable(r.Method) {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	switch path {
	case "/frame.css":
		asset(w, sheetType, immutable, []byte(themeFile("frame.css")))
		return
	case "/blocks.css":
		asset(w, sheetType, immutable, []byte(themeFile("blocks/blocks.css")))
		return
	}
	if serveScript(w, path) {
		return
	}
	for prefix, serve := range map[string]func(http.ResponseWriter, *http.Request, string){
		"/styles/": serveSheet, "/preview/": servePreview, "/islands/": serveIsland,
	} {
		if rest, matches := strings.CutPrefix(path, prefix); matches {
			serve(w, r, rest)
			return
		}
	}
	serveReservedFile(w, r, path)
}

func serveReservedFile(w http.ResponseWriter, r *http.Request, path string) {
	runtime, err := activeRuntime(r.Context())
	if err != nil {
		unavailable(w, r, "could not load the site pages", err)
		return
	}
	if rest, matches := strings.CutPrefix(path, "/appearance/"); matches {
		serveIdentityFile(w, r, rest)
		return
	}
	if path == "/logo" {
		serveLogo(w, r)
		return
	}
	if rest, matches := strings.CutPrefix(path, "/plugins/"); matches && strings.HasSuffix(rest, ".css") {
		if css, known := runtime.styles[strings.TrimSuffix(rest, ".css")]; known {
			asset(w, sheetType, immutable, []byte(css))
		} else {
			notFound(w)
		}
		return
	}
	if rest, matches := strings.CutPrefix(path, "/themes/"); matches {
		serveThemeFile(w, r, rest)
		return
	}
	served := false
	if rest, matches := strings.CutPrefix(path, "/fonts/"); matches && strings.Contains(rest, "/") {
		record, file, _ := strings.Cut(rest, "/")
		served, err = serveFont(w, r, record, file)
	} else {
		served, err = runtime.serveImage(w, r)
	}
	if err != nil {
		slog.WarnContext(r.Context(), "could not serve a site file", "error", err, "path", path)
	}
	if !served || err != nil {
		notFound(w)
	}
}

func (publicSite) Serve(w http.ResponseWriter, r *http.Request) {
	r = r.WithContext(remembering(r.Context()))
	v := &visit{w: w, r: r, ctx: r.Context(), mount: webapp.SitePrefix(r.Context()), full: r.URL.EscapedPath()}
	var err error
	if v.config, v.settings, err = settingsOf(v.ctx); err == nil {
		v.preview = activePreview(r)
		if v.preview != nil && v.preview.record == nil {
			v.runtime, err = runtimeWith(v.ctx, v.preview.theme)
		} else {
			v.runtime, err = activeRuntime(v.ctx)
		}
	}
	if err != nil {
		unavailable(w, r, "could not load the site pages", err)
		return
	}
	v.accounts = v.settings.Accounts || v.runtime.usesCustomers
	if readable(r.Method) && v.full == site.SitemapPath {
		v.sitemap()
		return
	}
	if readable(r.Method) && v.full == site.RobotsPath && v.mount == "" {
		v.robots()
		return
	}
	v.language, v.path = languageAt(v.mount, v.full, v.settings.Languages)
	if v.accounts {
		v.customer = signedIn(r)
		if first, _ := firstSegment(v.path); first == accountRoots[0] || first == accountRoots[1] {
			if known := v.context(); known != nil {
				v.account(known)
			}
			return
		}
	}
	if !readable(r.Method) {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !v.feed() && !v.movedHome() {
		v.page()
	}
}

func (v *visit) surroundings() *surroundings {
	return &surroundings{v.config, v.settings, v.runtime, v.language, v.path, v.accounts}
}

func (v *visit) context() *siteContext {
	known, err := v.surroundings().context(v.ctx, v.customer)
	if err != nil {
		unavailable(v.w, v.r, "could not load the site context", err)
		return nil
	}
	return known
}

func (v *visit) feed() bool {
	path, feed := strings.CutSuffix(v.path, site.FeedSegment)
	if !feed {
		return false
	}
	path = rootedPath(path)
	found, err := v.runtime.find(v.ctx, path)
	if err != nil || found == nil {
		return false
	}
	profile, err := organization.Find(v.ctx)
	if err != nil {
		profile = nil
	}
	wanted := &feedRequest{
		origin: originOf(strings.TrimRight(v.config.SiteBaseURL(), "/")), prefix: v.language.prefix(), locale: v.language.locale(profile),
		path: path, translation: v.language.code,
	}
	if profile != nil {
		wanted.siteName = profile.Name
	}
	return v.runtime.serveFeed(v.w, v.r, found, wanted, "feed|"+v.full+"|"+v.runtime.revision)
}

func (v *visit) movedHome() bool {
	if v.path == "/" || v.preview != nil {
		return false
	}
	home, err := v.runtime.homeTarget(v.ctx, v.settings, v.language.code)
	if err != nil || home == nil || home.path != v.path {
		return false
	}
	location := v.language.prefix() + "/"
	if v.r.URL.RawQuery != "" {
		location += "?" + v.r.URL.RawQuery
	}
	movedForever(v.w, location)
	return true
}

func (s *surroundings) route(ctx context.Context) (*foundRoute, error) {
	path := s.current
	if path == "/" {
		home, err := s.runtime.homeTarget(ctx, s.settings, s.language.code)
		if err != nil {
			slog.WarnContext(ctx, "could not resolve the site home page", "error", err)
		} else if home != nil {
			path = home.path
		}
	}
	if path == s.current && isSearch(path) {
		return nil, nil
	}
	return s.runtime.find(ctx, path)
}

func (v *visit) cacheKey(found *foundRoute) string {
	page := 1
	if found.page.Source.Kind == site.List {
		page = requestedPage(v.r.URL.RawQuery)
	}
	return strings.ToLower(v.r.Host) + "|" + v.runtime.revision + "|" + v.full + "|" + strconv.Itoa(page)
}

func (v *visit) page() {
	found, err := v.surroundings().route(v.ctx)
	if err != nil {
		unavailable(v.w, v.r, "could not resolve the site route", err)
		return
	}
	key := ""
	if found != nil && v.customer == nil && v.preview == nil {
		key = v.cacheKey(found)
		syncPages(v.ctx)
		if kept := cachedAt(v.ctx, key); kept != nil && !found.page.NeedsCustomer() {
			v.answer(kept, false)
			return
		}
	}
	address := unknownAddress
	if ip := change.From(v.ctx).IP; ip != nil {
		address = *ip
	}
	if pageRenders.Check(v.ctx, address, tooManyPages) != nil {
		plainText(v.w, http.StatusTooManyRequests, tooManyPages)
		return
	}
	known := v.context()
	switch {
	case known == nil:
	case found == nil && v.path == "/":
		v.template(known, http.StatusOK, welcomeTemplate, object{})
	case found == nil && isSearch(v.path):
		v.search(known)
	case found == nil:
		v.missing(known)
	case found.page.NeedsCustomer() && v.customer == nil:
		v.askSignIn(known)
	default:
		v.show(known, found, key)
	}
}

func (v *visit) askSignIn(known *siteContext) {
	if !v.accounts {
		v.fallback(known, http.StatusNotFound)
		return
	}
	paths, prefix := accountPathsIn(textAt(known.site, "locale")), v.language.prefix()
	current := prefix + v.path
	if v.r.URL.RawQuery != "" {
		current += "?" + v.r.URL.RawQuery
	}
	seeOther(v.w, textAt(paths.addresses(prefix), "login")+"?next="+formEncoded(current))
}

func (v *visit) show(known *siteContext, found *foundRoute, key string) {
	shown, err := (&rendering{
		siteRuntime: v.runtime, siteContext: known, found: found, path: v.path, query: v.r.URL.RawQuery, preview: v.preview, customer: v.customer,
	}).run(v.ctx)
	switch {
	case err != nil:
		slog.WarnContext(v.ctx, "could not render a site page", "error", err, "path", v.full)
		v.fallback(known, http.StatusInternalServerError)
		return
	case shown == nil:
		v.missing(known)
		return
	case shown.location != "":
		movedForever(v.w, shown.location)
		return
	}
	html := shown.html
	if v.preview != nil {
		theme, err := v.runtime.themeName(v.ctx)
		if err != nil {
			slog.WarnContext(v.ctx, "could not read the product name", "error", err)
		}
		html = withBanner(html, theme, textAt(known.site, "locale"), v.preview.record != nil)
	}
	page := newPage(html, v.runtime.securityPolicy(found.owner))
	cacheable := key != "" && !found.page.NeedsCustomer()
	if cacheable {
		lifetime := entryLifetime
		if shown.live {
			lifetime = liveLifetime
		}
		keepPage(v.ctx, key, page, append(shown.tags, known.tags...), lifetime)
	}
	v.answer(page, !cacheable)
}

func (s *siteRuntime) themeName(ctx context.Context) (string, error) {
	for _, theme := range s.themes {
		if theme.Key == s.theme {
			return theme.Name, nil
		}
	}
	profile, err := organization.Find(ctx)
	if err != nil || profile == nil {
		return "Aphel", err
	}
	return profile.ProductName(), nil
}

func (v *visit) answer(page *cachedPage, personal bool) {
	header := v.w.Header()
	header.Set("ETag", page.etag)
	caching := privateAnswer
	if !personal {
		caching = pageCaching
		header.Set("Vary", "Cookie")
	}
	if matchesTag(v.r, page.etag) {
		header.Set("Cache-Control", caching)
		v.w.WriteHeader(http.StatusNotModified)
		return
	}
	htmlAnswer(v.w, http.StatusOK, page.html, page.csp, caching)
}

func (v *visit) missing(known *siteContext) {
	if location, permanent := v.redirected(); location != "" {
		if permanent {
			movedForever(v.w, location)
		} else {
			moveTo(v.w, http.StatusFound, location, "no-store")
		}
		return
	}
	v.fallback(known, http.StatusNotFound)
}

func (v *visit) redirected() (location string, permanent bool) {
	whole, inner, prefix := rootedPath(v.full), rootedPath(v.path), v.language.prefix()
	redirect, position, err := pathRedirectFrom(v.ctx, whole, inner)
	if err == nil {
		if redirect != nil {
			base := []string{v.mount, prefix}[position]
			if !strings.HasPrefix(redirect.Target, "/") {
				base = ""
			}
			return base + redirect.Target, redirect.Permanent
		}
		location, err = v.runtime.movedPrefix(v.ctx, v.path)
	}
	if err != nil {
		slog.WarnContext(v.ctx, "could not read the site redirects", "error", err)
		return "", false
	}
	if location == "" {
		return "", false
	}
	return prefix + location, true
}

func (v *visit) search(known *siteContext) {
	words, prefix := requestedSearch(v.r.URL.RawQuery), v.language.prefix()
	results, err := v.runtime.search(v.ctx, words, prefix, v.language.code)
	if err != nil {
		slog.ErrorContext(v.ctx, "could not search the site", "error", err)
		v.fallback(known, http.StatusServiceUnavailable)
		return
	}
	letters := len([]rune(words))
	v.template(known, http.StatusOK, searchTemplate, object{
		"query": words, "short": letters > 0 && letters < shortestQuery, "results": results, "action": prefix + v.path,
	})
}

func (v *visit) template(known *siteContext, status int, name string, page object) {
	if err := v.rendered(known, status, name, page); err != nil {
		slog.WarnContext(v.ctx, "could not render a site page", "error", err, "template", name)
		v.fallback(known, http.StatusNotFound)
	}
}

func (v *visit) rendered(known *siteContext, status int, name string, page object) error {
	template, err := v.runtime.environment.GetTemplate(name)
	if err != nil {
		return err
	}
	html, err := template.RenderCtx(v.ctx, object{"site": known.site, "page": page, "customer": known.customer})
	if err == nil {
		htmlAnswer(v.w, status, html, v.runtime.securityPolicy(""), "no-store")
	}
	return err
}

func (v *visit) fallback(known *siteContext, status int) {
	name := errorTemplate
	if status == http.StatusNotFound {
		name = notFoundTemplate
	}
	if v.rendered(known, status, name, object{}) != nil {
		v.w.WriteHeader(status)
	}
}

func (s *siteRuntime) draft(ctx context.Context, shown *preview, address string) (html string, known bool, err error) {
	config, settings, err := settingsOf(ctx)
	if err != nil {
		return "", false, err
	}
	around := &surroundings{config: config, settings: settings, runtime: s, accounts: settings.Accounts || s.usesCustomers}
	around.language, around.current = languageAt(config.Mounts.Site.Prefix(), address, settings.Languages)
	context, err := around.context(ctx, nil)
	if err != nil {
		return "", false, err
	}
	found, err := around.route(ctx)
	if err != nil || found == nil {
		return "", false, err
	}
	page, err := (&rendering{siteRuntime: s, siteContext: context, found: found, path: around.current, preview: shown}).run(ctx)
	if err != nil || page == nil || page.location != "" {
		return "", false, err
	}
	return page.html, true, nil
}
