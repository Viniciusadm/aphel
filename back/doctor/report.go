package doctor

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/migrate"
	"aphel/module"
	"aphel/system"
	"aphel/version"
)

type report struct {
	mysql      *string
	checks     []Check
	migrations *migrate.Status
	modules    []migrate.Inventory
	workers    []system.Heartbeat
}

func Unreachable(app *module.App, problem string) string {
	found := &report{checks: []Check{{"database", Failed, problem}}, modules: migrate.Compiled(app)}
	return found.finish()
}

func Examine(ctx context.Context, app *module.App, db *database.DB) string {
	settings := system.FromEnvironment()
	found := &report{mysql: MySQLVersion(ctx, db)}
	found.checks = append(found.checks, Check{"database", Fine, "connected"}, MySQL(found.mysql))
	status, err := migrate.Inspect(ctx, db, app)
	if err != nil {
		found.checks = append(found.checks, Check{"migrations", Failed, "could not read the migration history"})
	} else {
		found.checks, found.migrations = append(found.checks, Migrations(status)), status
	}
	found.checks = append(found.checks, workers(ctx, db, settings)...)
	found.workers, _ = system.Heartbeats(ctx, db)
	if found.modules, err = migrate.Installed(ctx, db, app); err != nil {
		found.modules = migrate.Compiled(app)
	}
	found.checks = append(found.checks, Storage(ctx))
	found.checks = append(found.checks, Disks(ctx, settings.FreeDiskMB)...)
	found.checks = append(found.checks, mail(ctx))
	return found.finish()
}

func (r *report) finish() string {
	metrics := "disabled"
	if system.FromEnvironment().MetricsToken != "" {
		metrics = "enabled (/metrics, bearer token)"
	}
	r.checks = append(r.checks, encryption(), Check{"metrics endpoint", Fine, metrics})
	collected := collect(currentEnvironment())
	return redact(r.render(collected.lines), collected.secrets)
}

func stamp(moment time.Time) string { return moment.UTC().Format(time.RFC3339) }

func (r *report) render(settings []setting) string {
	var out strings.Builder
	mysql := "unknown"
	if r.mysql != nil {
		mysql = *r.mysql
	}
	fmt.Fprintf(&out, "# Aphel doctor report\n\n- Generated at: %s\n- Aphel version: %s\n- OS / architecture: %s / %s\n- MySQL server: %s\n",
		stamp(clock.Now()), version.Current, runtime.GOOS, system.Architecture(), mysql)
	out.WriteString("\n## Services\n\n| Check | Status | Detail |\n| --- | --- | --- |\n")
	for _, check := range r.checks {
		fmt.Fprintf(&out, "| %s | %s | %s |\n", check.Name, check.Verdict, cell(check.Detail))
	}
	out.WriteString("\n## Configuration\n\nOnly non-secret settings are shown verbatim; secrets appear as configured / not configured.\n\n" +
		"| Variable | Value |\n| --- | --- |\n")
	for _, one := range settings {
		fmt.Fprintf(&out, "| %s | %s |\n", one.name, one.value)
	}
	r.renderMigrations(&out)
	out.WriteString("\n## Modules (compiled in)\n\n| Key | Version | Compatibility | Enabled |\n| --- | --- | --- | --- |\n")
	for _, one := range r.modules {
		enabled := "no"
		if one.Enabled {
			enabled = "yes"
		}
		fmt.Fprintf(&out, "| %s | %s | %s | %s |\n", one.Key, one.Version, one.Compatibility, enabled)
	}
	out.WriteString("\n## Workers\n\n")
	if len(r.workers) == 0 {
		out.WriteString("No worker heartbeat recorded.\n")
	}
	for _, one := range r.workers {
		fmt.Fprintf(&out, "- %s %s (version %s), started %s, last seen %s\n",
			one.Role, one.Instance, one.Version, stamp(one.StartedAt()), stamp(one.SeenAt()))
	}
	return out.String()
}

func (r *report) renderMigrations(out *strings.Builder) {
	out.WriteString("\n## Migrations\n\n")
	if r.migrations == nil {
		out.WriteString("Not available (database unreachable).\n")
		return
	}
	kernel, latest := r.migrations.Kernel, "none"
	if kernel.Latest != nil {
		latest = fmt.Sprint(*kernel.Latest)
	}
	fmt.Fprintf(out, "- Core: %d applied of %d known, latest applied %s, %d pending\n", kernel.Applied, kernel.Known, latest, len(kernel.Pending))
	for _, entry := range kernel.Pending {
		fmt.Fprintf(out, "  - pending %d %s\n", entry.Version, entry.Description)
	}
	for _, problem := range r.migrations.Problems {
		fmt.Fprintf(out, "  - problem: %s\n", problem)
	}
	for _, one := range r.migrations.Modules {
		fmt.Fprintf(out, "- Module `%s`: %d applied, %d pending\n", one.Key, one.Applied, len(one.Pending))
	}
}
