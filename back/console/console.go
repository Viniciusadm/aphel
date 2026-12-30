package console

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"aphel/fault"
	"aphel/httpapi"
	"aphel/tenancy"
	"aphel/webapp"
)

const (
	prefix         = "/api/console/v1"
	reservedPrefix = "/_aphel/"
	stylesPrefix   = "/api/v1/public/ui/"
)

type Console struct {
	Control   *tenancy.Control
	Directory *tenancy.Directory
	Runtimes  *tenancy.Runtimes
	Proxies   httpapi.Proxies
	Host      string

	signIns attempts
}

func (c *Console) secure() bool {
	switch c.Host {
	case "localhost", "127.0.0.1", "[::1]":
		return false
	}
	return !strings.HasSuffix(c.Host, ".localhost")
}

func (c *Console) Handler() http.Handler {
	router := httpapi.NewRouter(http.HandlerFunc(c.shell))
	routes := httpapi.NewGroup(router, c.member).Under(prefix)
	c.mountSessions(routes)
	c.mountOperators(routes)
	c.mountBrand(routes)
	c.mountTenants(routes)
	c.mountModules(routes)
	c.mountPlugins(routes)
	mountUpdates(routes)
	return router
}

func (c *Console) shell(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if asset, reserved := strings.CutPrefix(path, reservedPrefix); reserved {
		webapp.ConsoleAsset(w, asset)
		return
	}
	if strings.HasPrefix(path, stylesPrefix) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		return
	}
	if path == "/api" || strings.HasPrefix(path, "/api/") {
		httpapi.Fail(w, r, fault.New(fault.NotFound, "", "route was not found"))
		return
	}
	webapp.ConsoleShell(w, path, c.shellBrand(r.Context()))
}

func (c *Console) refresh(ctx context.Context) {
	if err := c.Directory.Refresh(ctx); err != nil {
		slog.WarnContext(ctx, "could not refresh the tenant directory", "error", err)
		return
	}
	c.Runtimes.Retain(c.Directory)
}
