package isolation

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"aphel/clock"
	"aphel/installer"
	"aphel/module"
	"aphel/tenancy"
)

const domain = "tenancy-check.invalid"

type Outcome struct {
	Name   string
	Passed bool
	Detail string
}

type side struct {
	tenant   *tenancy.Tenant
	host     string
	email    string
	password string
	opened   *tenancy.Opened
	cookie   string
}

func (s *side) in(ctx context.Context) context.Context { return s.opened.In(ctx) }

type check struct {
	control    *tenancy.Control
	dispatcher *tenancy.Dispatcher
	handler    http.Handler
	first      *side
	second     *side
	module     string
	marker     string
	teamID     string
}

type step struct {
	name  string
	needs func() string
	run   func(context.Context) (string, error)
}

func Check(ctx context.Context, control *tenancy.Control, dispatcher *tenancy.Dispatcher) ([]Outcome, error) {
	id := clock.NewID()
	suffix := id[len(id)-8:]
	slugs := []string{"isocheck-" + suffix + "-a", "isocheck-" + suffix + "-b"}
	defer cleanup(context.WithoutCancel(ctx), control, slugs)
	running := &check{
		control: control, dispatcher: dispatcher, handler: dispatcher.Handler(),
		module: independent(control.App), marker: "Isolation marker " + suffix,
	}
	defer dispatcher.Runtimes.Clear()
	for index, slug := range slugs {
		created, err := running.create(ctx, slug, index == 0)
		if err != nil {
			return nil, err
		}
		if index == 0 {
			running.first = created
		} else {
			running.second = created
		}
	}
	if err := dispatcher.Directory.Refresh(ctx); err != nil {
		return nil, err
	}
	for _, one := range []*side{running.first, running.second} {
		opened, release, err := dispatcher.Runtimes.Use(ctx, one.tenant)
		if err != nil {
			return nil, err
		}
		release()
		one.opened = opened
	}
	return running.judge(ctx), nil
}

func independent(app *module.App) string {
	for _, declared := range app.Modules() {
		if !declared.Required && len(declared.Requires) == 0 {
			return declared.Key
		}
	}
	return ""
}

func (c *check) create(ctx context.Context, slug string, first bool) (*side, error) {
	host, label := slug+"."+domain, "B"
	created := &side{host: host, email: "admin-" + slug + "@" + domain, password: strings.ReplaceAll(clock.NewID(), "-", "")}
	address := "https://" + host
	install := installer.Request{
		Organization: "Isolation check " + slug, Timezone: "UTC", Currency: "USD", Locale: "en",
		AdminName: "Isolation check", AdminEmail: created.email, Password: created.password, BaseURL: &address,
	}
	if first {
		label = "A"
		if c.module != "" {
			install.Modules = []string{c.module}
		}
	}
	slog.InfoContext(ctx, "creating a throwaway tenant", "tenant", slug)
	one, err := c.control.Register(ctx, tenancy.Actor{}, tenancy.Registration{Slug: slug, Name: "Isolation check " + label, Hosts: []string{host}})
	if err != nil {
		return nil, err
	}
	created.tenant = one
	return created, c.control.Provision(ctx, one, &install)
}

func cleanup(ctx context.Context, control *tenancy.Control, slugs []string) {
	for _, slug := range slugs {
		if found, err := control.Find(ctx, slug); err != nil || found == nil {
			continue
		}
		slog.InfoContext(ctx, "deleting the throwaway tenant", "tenant", slug)
		one, err := control.BeginDeletion(ctx, tenancy.Actor{}, slug, "")
		if err == nil {
			_, err = control.Delete(ctx, tenancy.Actor{}, one, "")
		}
		if err != nil {
			slog.ErrorContext(ctx, "could not delete the throwaway tenant", "tenant", slug, "error", err)
		}
	}
}

func (c *check) judge(ctx context.Context) []Outcome {
	always := func() string { return "" }
	signedIn := func() string {
		if c.second.cookie == "" {
			return "skipped: signing in failed"
		}
		return ""
	}
	withTeam := func() string {
		if skipped := signedIn(); skipped != "" || c.teamID != "" {
			return skipped
		}
		return "skipped: the team was not created"
	}
	steps := []step{
		{"database per tenant", always, c.databases},
		{"fail closed outside a tenant", always, c.outside},
		{"tenant-local state", always, c.localState},
		{"enabled modules", always, c.modules},
		{"stored files", always, c.files},
		{"unknown hosts", always, c.unknownHosts},
		{"sessions", always, c.sessions},
		{"records and lists", signedIn, c.records},
		{"events", withTeam, c.events},
		{"suspended tenants", signedIn, c.suspension},
	}
	var outcomes []Outcome
	for _, one := range steps {
		if skipped := one.needs(); skipped != "" {
			outcomes = append(outcomes, Outcome{one.name, false, skipped})
			continue
		}
		detail, err := one.run(ctx)
		if err != nil {
			detail = err.Error()
		}
		outcomes = append(outcomes, Outcome{one.name, err == nil, detail})
	}
	return outcomes
}

func broken(format string, arguments ...any) (string, error) {
	return "", fmt.Errorf(format, arguments...)
}
