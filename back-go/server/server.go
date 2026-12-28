package server

import (
	"context"
	"io"
	"net/http"
	"strings"

	"aphel/fault"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/module"
	"aphel/tenant"
)

type Server struct {
	App     *module.App
	Proxies httpapi.Proxies
	Tenant  func(*http.Request) (*tenant.Tenant, error)
}

func (s *Server) Handler() http.Handler {
	router := httpapi.NewRouter(http.HandlerFunc(notFound))
	gate := &identity.Gate{App: s.App, Proxies: s.Proxies}
	routes := httpapi.NewGroup(router, gate.Member)
	gate.Mount(routes)
	s.App.Mount(routes)
	router.Handle(http.MethodGet, "/_aphel/health", http.HandlerFunc(health))
	var handler http.Handler = idempotent{gate, router}
	handler = sameSite(identity.Remember(handler))
	handler = crossOrigin(tokenLimited(handler))
	return identified(recovered(s.located(handler)))
}

func (s *Server) located(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current, err := s.Tenant(r)
		if err != nil {
			httpapi.Fail(w, r, err)
			return
		}
		ctx := module.With(tenant.With(r.Context(), current), s.App)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func Single(current *tenant.Tenant) func(*http.Request) (*tenant.Tenant, error) {
	return func(*http.Request) (*tenant.Tenant, error) { return current, nil }
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, "ok")
}

func notFound(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		httpapi.Fail(w, r, fault.New(fault.NotFound, "", "route was not found"))
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (s *Server) Run(ctx context.Context, address string) error {
	server := &http.Server{Addr: address, Handler: s.Handler()}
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
