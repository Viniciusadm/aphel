package tenancy

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"aphel/fault"
	"aphel/httpapi"
)

const healthPath = "/_aphel/health"

type Dispatcher struct {
	Directory   *Directory
	Runtimes    *Runtimes
	App         http.Handler
	Console     http.Handler
	Health      http.Handler
	ConsoleHost string
}

func (d *Dispatcher) Handler() http.Handler {
	router := httpapi.NewRouter(http.HandlerFunc(d.dispatch))
	router.Handle(http.MethodGet, "/_aphel/tenancy/tls/authorize", httpapi.Handler(d.authorize))
	return router
}

type domainQuery struct {
	Domain string `query:"domain"`
}

func (d *Dispatcher) authorize(w http.ResponseWriter, r *http.Request) error {
	query, err := httpapi.Query[domainQuery](r)
	if err != nil {
		return err
	}
	status := http.StatusForbidden
	host, valid := NormalizeHost(query.Domain)
	if valid && host == strings.ToLower(query.Domain) {
		if found := d.Directory.Host(host); found != nil && found.active() {
			status = http.StatusNoContent
		}
	}
	w.WriteHeader(status)
	return nil
}

func (d *Dispatcher) dispatch(w http.ResponseWriter, r *http.Request) {
	host, valid := NormalizeHost(r.Host)
	var found *Tenant
	if valid {
		found = d.Directory.Host(host)
	}
	if r.URL.Path == healthPath && (found == nil || !found.active()) {
		d.Health.ServeHTTP(w, r)
		return
	}
	if valid && d.Console != nil && host == d.ConsoleHost {
		d.Console.ServeHTTP(w, r)
		return
	}
	if found == nil {
		unknownHost.answer(w, r)
		return
	}
	if !found.active() {
		outOfService.answer(w, r)
		return
	}
	opened, release, err := d.Runtimes.Use(r.Context(), found)
	if err != nil {
		slog.ErrorContext(r.Context(), "could not start the tenant runtime", "tenant", found.Slug, "error", err)
		outOfService.answer(w, r)
		return
	}
	defer release()
	d.App.ServeHTTP(w, r.WithContext(opened.In(r.Context())))
}

type refusal struct {
	problem  *fault.Error
	title    string
	messages [2]string
}

var (
	unknownHost = refusal{
		fault.New(fault.NotFound, "tenant_not_found", "no organization is served at this address"),
		"Endereço não encontrado · Address not found",
		[2]string{"Nenhuma empresa é atendida neste endereço.", "No organization is served at this address."},
	}
	outOfService = refusal{
		fault.New(fault.Unavailable, "tenant_unavailable", "this organization is temporarily unavailable"),
		"Indisponível no momento · Temporarily unavailable",
		[2]string{"Este sistema está indisponível no momento. Tente de novo mais tarde.", "This organization is temporarily unavailable. Please try again later."},
	}
)

const page = `<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%[1]s</title></head>` +
	`<body style="font-family: system-ui, sans-serif; max-width: 32rem; margin: 20vh auto; padding: 0 1rem; color: #222"><h1 style="font-size: 1.25rem">%[1]s</h1><p>%[2]s</p><p>%[3]s</p></body></html>`

func (a refusal) answer(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		httpapi.Fail(w, r, a.problem)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(a.problem.Status())
	fmt.Fprintf(w, page, a.title, a.messages[0], a.messages[1])
}
