package server

import (
	"context"
	"io"
	"net/http"
	"time"

	"aphel/change"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/installer"
	"aphel/module"
	"aphel/system"
	"aphel/tenant"
	"aphel/webapp"
)

const headerTime = 30 * time.Second

type Server struct {
	App     *module.App
	Proxies httpapi.Proxies
}

func (s *Server) routes(gate *identity.Gate) *httpapi.Router {
	router := httpapi.NewRouter(webapp.Handler)
	routes := httpapi.NewGroup(router, gate.Member).ByPerson(gate.Personal)
	gate.Mount(routes)
	s.App.Mount(routes)
	system.MountUpdates(routes, gate)
	installer.Mount(routes, gate)
	mountDocument(router)
	router.Handle(http.MethodGet, "/_aphel/health", http.HandlerFunc(Health))
	router.Handle(http.MethodGet, "/_aphel/health/ready", httpapi.Handler(system.Ready))
	router.Handle(http.MethodGet, "/_aphel/metrics", httpapi.Handler(responses.Expose))
	return router
}

func (s *Server) Handler() http.Handler {
	gate := &identity.Gate{App: s.App, Proxies: s.Proxies}
	var handler http.Handler = idempotent{gate, s.visited(s.routes(gate))}
	handler = SameSite(gate.Remember(handler))
	return crossOrigin(tokenLimited(handler))
}

func (s *Server) visited(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(change.With(r.Context(), change.Circumstances{IP: s.Proxies.ClientIP(r)})))
	})
}

func Alone(app *module.App, current *tenant.Tenant, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(module.With(tenant.With(r.Context(), current), app)))
	})
}

func Observed(next http.Handler) http.Handler { return identified(counted(recovered(next))) }

func Health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, "ok")
}

func Run(ctx context.Context, address string, handler http.Handler) error {
	server := &http.Server{Addr: address, Handler: Observed(handler), ReadHeaderTimeout: headerTime}
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		stopped <- server.Shutdown(context.WithoutCancel(ctx))
	}()
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return <-stopped
}
