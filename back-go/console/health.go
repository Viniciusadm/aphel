package console

import (
	"context"
	"net/http"
	"net/netip"
	"os"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/httpapi"
	"aphel/installer"
	"aphel/modadmin"
	"aphel/system"
	"aphel/tenancy"
	"aphel/tenant"
)

type Worker struct {
	Instance   string  `json:"instance_id"`
	Hostname   *string `json:"hostname"`
	Version    string  `json:"version"`
	LastSeenAt string  `json:"last_seen_at"`
}

type Queue struct {
	Pending   int64 `json:"ready"`
	Scheduled int64 `json:"scheduled"`
	Running   int64 `json:"running"`
	Failed    int64 `json:"failed"`
}

type Health struct {
	Available         bool     `json:"available"`
	Error             *string  `json:"error"`
	Queue             Queue    `json:"queue"`
	OldestReady       *int64   `json:"oldest_ready_age_seconds"`
	Workers           []Worker `json:"workers"`
	PendingMigrations int      `json:"pending_migrations"`
	PluginErrors      []string `json:"plugin_backend_errors"`
	RecentFailures    int      `json:"recent_failures"`
}

type CatalogModule struct {
	NeedsSettings bool     `json:"requires_configuration"`
	Key           string   `json:"key"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Dependencies  []string `json:"dependencies"`
}

type Catalog struct {
	PublicIP   *string             `json:"server_public_ip"`
	Modules    []CatalogModule     `json:"modules"`
	Blueprints []installer.Profile `json:"blueprints"`
	Exports    bool                `json:"export_available"`
}

func (c *Console) health(w http.ResponseWriter, r *http.Request) error {
	one, err := c.Control.Require(r.Context(), r.PathValue("slug"))
	if err != nil {
		return err
	}
	report := &Health{}
	if one.Status != tenancy.Active {
		problem := "the tenant is " + one.Status
		report.Error = &problem
	} else if err := c.within(r.Context(), one, report.collect); err != nil {
		problem := err.Error()
		report = &Health{Error: &problem}
	}
	if report.Workers == nil {
		report.Workers = []Worker{}
	}
	if report.PluginErrors == nil {
		report.PluginErrors = []string{}
	}
	return httpapi.Answer(w, http.StatusOK, report)
}

func (c *Console) within(ctx context.Context, one *tenancy.Tenant, work func(context.Context) error) error {
	opened, release, err := c.Runtimes.Use(ctx, one)
	if err != nil {
		return err
	}
	defer release()
	return work(access.With(opened.In(ctx), access.System()))
}

func (h *Health) collect(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	queue, err := system.Overview(ctx)
	if err != nil {
		return err
	}
	beats, err := system.Heartbeats(ctx, db)
	if err != nil {
		return err
	}
	for _, beat := range beats {
		if beat.Role == system.WorkerRole {
			h.Workers = append(h.Workers, Worker{beat.Instance, beat.Hostname, beat.Version, clock.Text(beat.SeenAt())})
		}
	}
	migrations, err := system.Migrations(ctx)
	if err != nil {
		return err
	}
	failures, err := system.Failures(ctx)
	if err != nil {
		return err
	}
	if plugins, err := modadmin.Plugins(ctx); err == nil {
		h.PluginErrors, _ = plugins.BackendErrors(ctx)
	}
	h.Available, h.Queue, h.OldestReady = true, Queue(queue.Counts), queue.OldestAge
	h.PendingMigrations, h.RecentFailures = migrations.PendingTotal, failures.Total()
	return nil
}

func (c *Console) catalog() Catalog {
	offered := Catalog{Modules: []CatalogModule{}, Blueprints: installer.Profiles(c.Control.App), Exports: c.Control.Exports()}
	if address, err := netip.ParseAddr(strings.TrimSpace(os.Getenv("APHEL_PUBLIC_IP"))); err == nil {
		written := address.String()
		offered.PublicIP = &written
	}
	for _, declared := range c.Control.App.Modules() {
		if !declared.Required {
			offered.Modules = append(offered.Modules, CatalogModule{
				modadmin.Unconfigured(declared), declared.Key, declared.Name, declared.Description, append([]string{}, declared.Requires...),
			})
		}
	}
	return offered
}
