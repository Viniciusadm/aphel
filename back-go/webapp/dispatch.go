package webapp

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/organization"
)

const (
	reserved     = organization.ReservedPrefix
	recovery     = organization.RecoveryPath
	siteSegment  = "site"
	siteReserved = reserved + "/" + siteSegment
)

type Site interface {
	Serve(w http.ResponseWriter, r *http.Request)
	ServeReserved(w http.ResponseWriter, r *http.Request)
}

type AppPages interface {
	ServeApp(w http.ResponseWriter, r *http.Request) (served bool)
}

type PublicPath string

type target int

const (
	nothing target = iota
	toReserved
	toApp
	toSite
	toRoot
)

type sitePrefixKey struct{}

func SitePrefix(ctx context.Context) string {
	prefix, _ := ctx.Value(sitePrefixKey{}).(string)
	return prefix
}

func ToolsURL(ctx context.Context) (string, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return "", err
	}
	sites, err := module.Extensions[Site](ctx)
	return toolsURL(config, len(sites) > 0), err
}

func toolsURL(config *organization.Config, site bool) string {
	if site {
		return strings.TrimRight(config.SiteBaseURL(), "/")
	}
	return config.AppBaseURL()
}

func hostMatches(requested, configured string) bool {
	requested = strings.ToLower(requested)
	name, _, _ := strings.Cut(requested, ":")
	return requested == configured || name == configured
}

func mounted(path, prefix string) bool {
	rest, under := strings.CutPrefix(path, prefix)
	return under && (rest == "" || strings.HasPrefix(rest, "/"))
}

func resolve(path, host, app string, site *organization.SiteMount) (target, string) {
	if mounted(path, recovery) {
		return toApp, recovery
	}
	if mounted(path, reserved) {
		return toReserved, reserved
	}
	inApp := app == "" || mounted(path, app)
	if site != nil {
		prefix := site.Prefix()
		here := (site.Host == nil || hostMatches(host, *site.Host)) && (prefix == "" || mounted(path, prefix))
		if here && (!inApp || len(prefix) > len(app) || len(prefix) == len(app) && site.Host != nil) {
			return toSite, prefix
		}
	}
	switch {
	case inApp:
		return toApp, app
	case path == "/":
		return toRoot, app + "/"
	}
	return nothing, ""
}

func moved(config *organization.Config, r *http.Request) string {
	site := config.Mounts.Site
	matches := func(host string) bool { return hostMatches(r.Host, host) }
	if site.Host == nil || !slices.ContainsFunc(site.RedirectHosts, matches) {
		return ""
	}
	return strings.TrimSuffix(config.SiteBaseURL(), site.Prefix()) + r.URL.RequestURI()
}

func under(r *http.Request, prefix string) (*http.Request, error) {
	rest := strings.TrimPrefix(r.URL.EscapedPath(), prefix)
	if rest == "" {
		rest = "/"
	}
	decoded, err := url.PathUnescape(rest)
	if err != nil {
		return nil, fault.New(fault.Validation, "", "invalid address")
	}
	inner := r.Clone(r.Context())
	inner.URL.Path, inner.URL.RawPath = decoded, rest
	return inner, nil
}

func Serve(w http.ResponseWriter, r *http.Request) error {
	path := r.URL.EscapedPath()
	if mounted(path, "/api") {
		return fault.New(fault.NotFound, "", "route was not found")
	}
	config, err := organization.Configuration(r.Context())
	if err != nil {
		return err
	}
	sites, err := module.Extensions[Site](r.Context())
	if err != nil {
		return err
	}
	var site Site
	var mount *organization.SiteMount
	if len(sites) > 0 {
		site, mount = sites[0], &config.Mounts.Site
		if location := moved(config, r); location != "" {
			w.Header().Set("Location", location)
			w.WriteHeader(http.StatusMovedPermanently)
			return nil
		}
	}
	found, prefix := resolve(path, r.Host, config.AppPrefix(), mount)
	switch found {
	case toReserved:
		return reservedPage(w, r, config, site)
	case toApp:
		return page(w, r, config, shell{prefix: prefix, tools: toolsURL(config, site != nil)})
	case toSite:
		return sitePage(w, r, config, site, prefix)
	case toRoot:
		w.Header().Set("Location", prefix)
		w.WriteHeader(http.StatusTemporaryRedirect)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
	return nil
}

func reservedPage(w http.ResponseWriter, r *http.Request, config *organization.Config, site Site) error {
	path := r.URL.EscapedPath()
	if site == nil || !mounted(path, siteReserved) {
		serveReserved(w, strings.TrimLeft(strings.TrimPrefix(path, reserved), "/"), config.AppPrefix(), &config.Profile)
		return nil
	}
	inner, err := under(r, siteReserved)
	if err == nil {
		site.ServeReserved(w, inner)
	}
	return err
}

func sitePage(w http.ResponseWriter, r *http.Request, config *organization.Config, site Site, prefix string) error {
	tool, err := isPublicTool(r, prefix)
	if err != nil {
		return err
	}
	if tool {
		return page(w, r, config, shell{prefix: prefix, tools: toolsURL(config, true), site: true})
	}
	inner, err := under(r.WithContext(context.WithValue(r.Context(), sitePrefixKey{}, prefix)), prefix)
	if err == nil {
		site.Serve(w, inner)
	}
	return err
}

func page(w http.ResponseWriter, r *http.Request, config *organization.Config, shown shell) error {
	tool, err := isPublicTool(r, shown.prefix)
	if err != nil {
		return err
	}
	shown.embeddable = tool
	inner, err := under(r, shown.prefix)
	if err != nil {
		return err
	}
	pages, err := module.Extensions[AppPages](r.Context())
	if err != nil {
		return err
	}
	for _, extension := range pages {
		if extension.ServeApp(w, inner) {
			return nil
		}
	}
	return shown.serve(w, inner, &config.Profile)
}

func isPublicTool(r *http.Request, prefix string) (bool, error) {
	paths, err := module.Extensions[PublicPath](r.Context())
	first, _, _ := strings.Cut(strings.TrimLeft(strings.TrimPrefix(r.URL.EscapedPath(), prefix), "/"), "/")
	return first != "" && slices.Contains(paths, PublicPath(first)), err
}

var Handler httpapi.Handler = Serve
