package tenancy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"aphel/config"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/module"
	"aphel/tenant"
)

func TestHostsAreNormalized(t *testing.T) {
	for written, expected := range map[string]string{
		" Acme.Example.COM. ": "acme.example.com", "acme.test:8080": "acme.test", "[::1]:3000": "[::1]",
		strings.Repeat("a", longestHost): strings.Repeat("a", longestHost),
	} {
		if host, valid := NormalizeHost(written); !valid || host != expected {
			t.Errorf("%q became %q, %t", written, host, valid)
		}
	}
	for _, written := range []string{"", "...", ":80", "[::1", "a b", "acme/test", "ação.test", strings.Repeat("a", longestHost+1)} {
		if host, valid := NormalizeHost(written); valid {
			t.Errorf("%q was accepted as %q", written, host)
		}
	}
}

func TestRegistrationsAreChecked(t *testing.T) {
	good := Registration{Slug: "acme-2", Name: " Acme ", Hosts: []string{"B.test", "a.test", "b.test."}}
	if err := good.check(); err != nil || good.Name != "Acme" || !slices.Equal(good.Hosts, []string{"b.test", "a.test"}) {
		t.Errorf("became %+v, %v", good, err)
	}
	for name, one := range map[string]struct {
		wanted Registration
		code   string
	}{
		"a short slug":      {Registration{Slug: "ab", Name: "A", Hosts: []string{"a"}}, "tenant_slug_invalid"},
		"a long slug":       {Registration{Slug: strings.Repeat("a", longestSlug+1), Name: "A", Hosts: []string{"a"}}, "tenant_slug_invalid"},
		"an uppercase slug": {Registration{Slug: "Acme", Name: "A", Hosts: []string{"a"}}, "tenant_slug_invalid"},
		"a double hyphen":   {Registration{Slug: "a--b", Name: "A", Hosts: []string{"a"}}, "tenant_slug_invalid"},
		"a hyphen outside":  {Registration{Slug: "abc-", Name: "A", Hosts: []string{"a"}}, "tenant_slug_invalid"},
		"an empty name":     {Registration{Slug: "acme", Name: "  ", Hosts: []string{"a"}}, "tenant_name_invalid"},
		"a long name":       {Registration{Slug: "acme", Name: strings.Repeat("é", longestName+1), Hosts: []string{"a"}}, "tenant_name_invalid"},
		"no host":           {Registration{Slug: "acme", Name: "A"}, "tenant_host_invalid"},
		"an invalid host":   {Registration{Slug: "acme", Name: "A", Hosts: []string{"a", "b/c"}}, "tenant_host_invalid"},
	} {
		if err := one.wanted.check(); !fault.Is(err, one.code) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

type stage struct {
	*testing.T
	*Control
	ctx context.Context
}

func open(t *testing.T) *stage {
	t.Helper()
	t.Chdir(t.TempDir())
	db := databasetest.Open(t)
	app, err := module.NewApp(module.Module{Key: "kernel", Required: true})
	if err != nil {
		t.Fatal(err)
	}
	address := strings.TrimSuffix(os.Getenv(databasetest.Variable), "/") + "/" + db.Name()
	control := &Control{db, app, config.Control{DatabaseURL: address, TenantConnections: 2}}
	if err := control.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return &stage{t, control, t.Context()}
}

func (s *stage) register(slug string, hosts ...string) *Tenant {
	s.Helper()
	one, err := s.Register(s.ctx, Actor{}, Registration{Slug: slug, Name: slug, Hosts: hosts})
	if err != nil {
		s.Fatal(err)
	}
	return one
}

func (s *stage) activate(one *Tenant) {
	s.Helper()
	if err := s.setStatus(s.ctx, one, Active); err != nil {
		s.Fatal(err)
	}
}

func (s *stage) empty(one *Tenant) {
	s.Helper()
	name, err := one.quotedDatabase()
	if err != nil {
		s.Fatal(err)
	}
	if _, err := database.Exec(s.ctx, s.DB, "CREATE DATABASE "+name); err != nil {
		s.Fatal(err)
	}
	s.Cleanup(func() {
		if _, err := database.Exec(context.Background(), s.DB, "DROP DATABASE IF EXISTS "+name); err != nil {
			s.Error(err)
		}
	})
}

func (s *stage) hosts(slug string) []Host {
	s.Helper()
	found, err := s.Summary(s.ctx, slug)
	if err != nil {
		s.Fatal(err)
	}
	return found.Hosts
}

func (s *stage) actions(one *Tenant) []string {
	s.Helper()
	found, err := database.All(s.ctx, s.DB, database.Value[string], "SELECT action FROM operator_audit WHERE tenant_id = ? ORDER BY occurred_at, id", one.ID)
	if err != nil {
		s.Fatal(err)
	}
	return found
}

func (s *stage) refused(situation string, err error, code string) {
	s.Helper()
	if !fault.Is(err, code) {
		s.Errorf("%s: got %v, expected %s", situation, err, code)
	}
}

func TestTenants(t *testing.T) {
	s := open(t)
	for _, one := range []struct {
		name  string
		check func(*stage)
	}{
		{"are registered whole or not at all", registeredWhole},
		{"always keep a primary host", primaryHostRemains},
		{"change only from the expected status", statusesAreExpected},
		{"are served by host while active", servedByHost},
		{"keep one runtime until they stop", oneRuntimeEach},
		{"are deleted only when marked", deletedWhenMarked},
	} {
		t.Run(one.name, func(t *testing.T) { one.check(&stage{t, s.Control, t.Context()}) })
	}
}

func registeredWhole(s *stage) {
	one := s.register("whole", "whole.test", "www.whole.test")
	if one.Status != provisioning || one.Database != s.DB.Name()+"_whole" || !one.Plugins {
		s.Errorf("registered %+v", one)
	}
	_, err := s.Register(s.ctx, Actor{}, Registration{Slug: "whole", Name: "Again", Hosts: []string{"again.test"}})
	s.refused("the same slug", err, "tenant_slug_taken")
	_, err = s.Register(s.ctx, Actor{}, Registration{Slug: "partial", Name: "Partial", Hosts: []string{"partial.test", "WHOLE.test"}})
	s.refused("a host in use", err, "tenant_host_taken")
	if found, err := s.Find(s.ctx, "partial"); err != nil || found != nil {
		s.Errorf("the refused tenant was kept: %+v, %v", found, err)
	}
	if hosts := s.hosts("whole"); !slices.Equal(hosts, []Host{{"whole.test", true}, {"www.whole.test", false}}) {
		s.Errorf("the hosts are %v", hosts)
	}
	_, err = s.Register(s.ctx, Actor{}, Registration{Slug: strings.Repeat("a", longestSlug), Name: "Long", Hosts: []string{"long.test"}})
	s.refused("a database name too long", err, "tenant_slug_invalid")
}

func primaryHostRemains(s *stage) {
	one := s.register("hosts", "one.test")
	s.register("neighbour", "neighbour.test")
	s.refused("the last host", s.RemoveHost(s.ctx, Actor{}, "hosts", "one.test"), "tenant_last_host")
	s.refused("a host of another tenant", s.AddHost(s.ctx, Actor{}, "hosts", "Neighbour.test"), "tenant_host_taken")
	s.refused("removing the host of another tenant", s.RemoveHost(s.ctx, Actor{}, "hosts", "neighbour.test"), "tenant_host_not_found")
	for _, host := range []string{"two.test", "three.test"} {
		if err := s.AddHost(s.ctx, Actor{}, "hosts", host); err != nil {
			s.Fatal(err)
		}
	}
	if err := s.SetPrimaryHost(s.ctx, Actor{}, "hosts", "two.test"); err != nil {
		s.Fatal(err)
	}
	if hosts := s.hosts("hosts"); !slices.Equal(hosts, []Host{{"two.test", true}, {"one.test", false}, {"three.test", false}}) {
		s.Errorf("the hosts are %v", hosts)
	}
	s.refused("an unknown primary host", s.SetPrimaryHost(s.ctx, Actor{}, "hosts", "four.test"), "tenant_host_not_found")
	if err := s.RemoveHost(s.ctx, Actor{}, "hosts", "two.test"); err != nil {
		s.Fatal(err)
	}
	if hosts := s.hosts("hosts"); len(hosts) != 2 || !hosts[0].Primary || hosts[1].Primary {
		s.Errorf("after removing the primary host: %v", hosts)
	}
	if found := s.actions(one); !slices.Equal(found, []string{"tenant.created", "tenant.host_added", "tenant.host_added", "tenant.primary_host_changed", "tenant.host_removed"}) {
		s.Errorf("audited %v", found)
	}
}

func statusesAreExpected(s *stage) {
	one := s.register("moves", "moves.test")
	s.refused("suspending before it is ready", s.Suspend(s.ctx, Actor{}, "moves"), "tenant_status_conflict")
	s.activate(one)
	s.refused("resuming while active", s.Resume(s.ctx, Actor{}, "moves"), "tenant_status_conflict")
	if err := s.Suspend(s.ctx, Actor{}, "moves"); err != nil {
		s.Fatal(err)
	}
	if err := s.Resume(s.ctx, Actor{}, "moves"); err != nil {
		s.Fatal(err)
	}
	s.refused("an unknown tenant", s.Suspend(s.ctx, Actor{}, "nobody"), "tenant_not_found")
}

func (s *stage) dispatcher() *Dispatcher {
	s.Helper()
	directory, err := Load(s.ctx, s.Control)
	if err != nil {
		s.Fatal(err)
	}
	named := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if current, err := tenant.From(r.Context()); err == nil {
				name += " " + current.Slug
			}
			w.Write([]byte(name))
		})
	}
	runtimes := NewRuntimes(s.Control)
	s.Cleanup(runtimes.Clear)
	return &Dispatcher{Directory: directory, Runtimes: runtimes, App: named("app"), Console: named("console"), Health: named("health"), ConsoleHost: "console.test"}
}

func servedByHost(s *stage) {
	served, paused := s.register("served", "served.test"), s.register("paused", "paused.test")
	s.empty(served)
	s.activate(served)
	s.activate(paused)
	if err := s.Suspend(s.ctx, Actor{}, "paused"); err != nil {
		s.Fatal(err)
	}
	handler := s.dispatcher().Handler()
	for _, one := range []struct {
		host, path string
		status     int
		body       string
	}{
		{"Served.test:443", "/api/v1/x", http.StatusOK, "app served"},
		{"served.test", healthPath, http.StatusOK, "app served"},
		{"paused.test", "/api/v1/x", http.StatusServiceUnavailable, "tenant_unavailable"},
		{"paused.test", "/", http.StatusServiceUnavailable, "<!doctype html>"},
		{"paused.test", healthPath, http.StatusOK, "health"},
		{"nobody.test", "/api/v1/x", http.StatusNotFound, "tenant_not_found"},
		{"nobody.test", "/", http.StatusNotFound, "<!doctype html>"},
		{"a b", "/", http.StatusNotFound, "<!doctype html>"},
		{"console.test", "/", http.StatusOK, "console"},
		{"x", "/_aphel/tenancy/tls/authorize?domain=served.test", http.StatusNoContent, ""},
		{"x", "/_aphel/tenancy/tls/authorize?domain=served.test:443", http.StatusForbidden, ""},
		{"x", "/_aphel/tenancy/tls/authorize?domain=paused.test", http.StatusForbidden, ""},
		{"x", "/_aphel/tenancy/tls/authorize?domain=nobody.test", http.StatusForbidden, ""},
	} {
		request := httptest.NewRequest(http.MethodGet, one.path, nil)
		request.Host = one.host
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, request)
		if answer.Code != one.status || !strings.Contains(answer.Body.String(), one.body) {
			s.Errorf("%s%s: %d %s", one.host, one.path, answer.Code, answer.Body)
		}
	}
}

func oneRuntimeEach(s *stage) {
	one := s.register("runs", "runs.test")
	s.empty(one)
	s.activate(one)
	dispatcher := s.dispatcher()
	directory, runtimes := dispatcher.Directory, dispatcher.Runtimes
	use := func() (*Opened, func()) {
		s.Helper()
		opened, release, err := runtimes.Use(s.ctx, directory.Tenant(one.ID))
		if err != nil {
			s.Fatal(err)
		}
		return opened, release
	}
	first, release := use()
	again, releaseAgain := use()
	releaseAgain()
	if first != again {
		s.Error("the tenant has two runtimes")
	}
	if err := s.Suspend(s.ctx, Actor{}, "runs"); err != nil {
		s.Fatal(err)
	}
	if err := directory.Refresh(s.ctx); err != nil {
		s.Fatal(err)
	}
	runtimes.Retain(directory)
	if _, err := database.First(s.ctx, first.db, database.Value[int], "SELECT 1"); err != nil {
		s.Errorf("the runtime closed under a request: %v", err)
	}
	release()
	_, _, err := runtimes.Use(s.ctx, directory.Tenant(one.ID))
	s.refused("a suspended tenant", err, "tenant_unavailable")
	if err := s.Resume(s.ctx, Actor{}, "runs"); err != nil {
		s.Fatal(err)
	}
	if err := directory.Refresh(s.ctx); err != nil {
		s.Fatal(err)
	}
	resumed, release := use()
	defer release()
	if resumed == first {
		s.Error("the stopped runtime came back")
	}
}

func deletedWhenMarked(s *stage) {
	one := s.register("ends", "ends.test")
	defer func() {
		if _, err := database.Exec(context.Background(), s.DB, "DROP DATABASE IF EXISTS "+database.Quote(one.Database)); err != nil {
			s.Error(err)
		}
	}()
	if err := s.Provision(s.ctx, one, nil); err != nil {
		s.Fatal(err)
	}
	if found, err := s.Summary(s.ctx, "ends"); err != nil || found.Status != Active || found.MigratedAt == nil || found.LastError != nil {
		s.Errorf("provisioned %+v, %v", found, err)
	}
	_, err := s.Delete(s.ctx, Actor{}, one, "")
	s.refused("an active tenant", err, "tenant_status_conflict")
	if found, err := s.Summary(s.ctx, "ends"); err != nil || found.LastError == nil {
		s.Errorf("the failure was not kept: %+v, %v", found, err)
	}
	if _, err := s.BeginDeletion(s.ctx, Actor{}, "ends", "export.zip"); err == nil {
		s.Error("an export was accepted without who exports")
	}
	marked, err := s.BeginDeletion(s.ctx, Actor{}, "ends", "")
	if err != nil {
		s.Fatal(err)
	}
	if _, err := s.Delete(s.ctx, Actor{}, marked, ""); err != nil {
		s.Fatal(err)
	}
	if left, err := database.Exists(s.ctx, s.DB, "SELECT 1 FROM information_schema.schemata WHERE schema_name = ?", one.Database); err != nil || left {
		s.Errorf("the database remains: %t, %v", left, err)
	}
	if found, err := s.Find(s.ctx, "ends"); err != nil || found != nil {
		s.Errorf("the tenant remains: %+v, %v", found, err)
	}
	if found := s.actions(one); !slices.Equal(found, []string{"tenant.created", "tenant.deletion_started", "tenant.deleted"}) {
		s.Errorf("audited %v", found)
	}
}
