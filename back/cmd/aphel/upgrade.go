package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"aphel/cli"
	"aphel/clock"
	"aphel/database"
	"aphel/doctor"
	"aphel/fault"
	"aphel/migrate"
	"aphel/system"
	"aphel/version"
)

const recovery = `The upgrade did not finish. MySQL does not roll back schema changes (DDL), so the database may be partially migrated.
To recover:
  1. Stop every Aphel process (serve and worker).
  2. Restore the backup taken before the upgrade, for example:
       docs/scripts/restore.sh /srv/backups/aphel/aphel-backup-<timestamp>
     (Docker: add --compose docker-compose.prod.yml; see docs/backup.md).
  3. Put the previous Aphel binary or image back in place and start it.
  4. Run ` + "`aphel doctor`" + ` and attach its report when opening an issue with the error above.`

var upgradeCommand = cli.Command{
	Name: "upgrade", Reach: cli.OneCompany,
	About: "Check requirements, confirm a backup and apply pending migrations",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		confirmed := flags.Bool("backup-confirmed", false, "Confirm that a backup of the database and of the files was taken right before this upgrade")
		only := flags.Bool("check", false, "Only check the requirements and list pending migrations")
		return func(ctx context.Context, call *cli.Call) error {
			call.Printf("Aphel upgrade to version %s\n\n", version.Current)
			if call.Settings.DatabaseURL == "" {
				return aborted("DATABASE_URL is not configured")
			}
			call.Printf("Requirements:\n")
			db, err := doctor.Connect(ctx, call.Settings.DatabaseURL)
			if err != nil {
				show(call, doctor.Check{Name: "database", Verdict: doctor.Failed, Detail: err.Error()})
				return aborted("the database is not reachable")
			}
			defer db.Close()
			show(call, doctor.Check{Name: "database", Verdict: doctor.Fine, Detail: "connected"})
			if ctx, err = call.On(ctx, db); err != nil {
				return err
			}
			before, err := requirements(ctx, call, db)
			switch {
			case err != nil:
				return err
			case before.PendingTotal == 0:
				call.Printf("\nThe database is already up to date. Nothing to do.\n")
				return nil
			case *only:
				call.Printf("\nCheck only (--check): nothing was changed.\n")
				return nil
			case !*confirmed && !backedUp(call):
				return aborted("a recent backup was not confirmed. Take one with docs/scripts/backup.sh and run again with --backup-confirmed")
			}
			return upgrade(ctx, call, db, before)
		}
	},
}

func aborted(reason string) error {
	fmt.Fprintf(os.Stderr, "\nUpgrade aborted: %s. Nothing was changed.\n", reason)
	return cli.ErrReported
}

func show(call *cli.Call, check doctor.Check) {
	call.Printf("  [%s] %s: %s\n", check.Verdict, check.Name, check.Detail)
}

func requirements(ctx context.Context, call *cli.Call, db *database.DB) (*migrate.Status, error) {
	server, storage := doctor.MySQL(doctor.MySQLVersion(ctx, db)), doctor.Storage(ctx)
	disks := doctor.Disks(ctx, system.FromEnvironment().FreeDiskMB)
	for _, check := range append([]doctor.Check{server, storage}, disks...) {
		show(call, check)
	}
	status, err := migrate.Inspect(ctx, db, call.App)
	if err != nil {
		return nil, aborted("could not read the migration history")
	}
	show(call, doctor.Migrations(status))
	plan(call, status)
	switch {
	case server.Verdict != doctor.Fine:
		return nil, aborted("the MySQL server does not meet the requirements")
	case storage.Verdict == doctor.Failed:
		return nil, aborted("the file storage is not writable")
	case slices.ContainsFunc(disks, func(disk doctor.Check) bool { return disk.Verdict == doctor.Failed }):
		return nil, aborted("there is not enough free disk space (free some space or lower UPGRADE_MIN_FREE_DISK_MB)")
	case len(status.Problems) > 0:
		return nil, aborted("the migration history is inconsistent: " + strings.Join(status.Problems, "; "))
	}
	return status, nil
}

func plan(call *cli.Call, status *migrate.Status) {
	call.Printf("\nPending migrations:\n")
	if status.PendingTotal == 0 {
		call.Printf("  none\n")
	}
	for _, entry := range status.Kernel.Pending {
		call.Printf("  core %d %s\n", entry.Version, entry.Description)
	}
	for _, one := range status.Modules {
		for _, entry := range one.Pending {
			call.Printf("  module %s %d %s\n", one.Key, entry.Version, entry.Description)
		}
	}
	call.Printf("\nModules:\n")
	for _, one := range status.Modules {
		call.Printf("  %s %s (requires Aphel >= %s): %s\n", one.Key, one.Version, one.Oldest, one.Compatibility)
	}
}

func backedUp(call *cli.Call) bool {
	if !cli.Interactive() {
		return false
	}
	call.Printf("\nHave you taken a backup of the database and of the files right before this upgrade (docs/scripts/backup.sh)? Type \"yes\" to continue: ")
	answer, err := cli.ReadLine()
	return err == nil && slices.Contains([]string{"yes", "y", "sim", "s"}, strings.ToLower(strings.TrimSpace(answer)))
}

func pendingSteps(status *migrate.Status) []string {
	var steps []string
	for _, entry := range status.Kernel.Pending {
		steps = append(steps, fmt.Sprintf("core:%d", entry.Version))
	}
	for _, one := range status.Modules {
		for _, entry := range one.Pending {
			steps = append(steps, fmt.Sprintf("%s:%d", one.Key, entry.Version))
		}
	}
	return steps
}

func appliedBetween(before, after *migrate.Status) []string {
	remaining := pendingSteps(after)
	for _, entry := range after.Kernel.Failed {
		remaining = append(remaining, fmt.Sprintf("core:%d", entry.Version))
	}
	applied := []string{}
	for _, step := range pendingSteps(before) {
		if !slices.Contains(remaining, step) {
			applied = append(applied, step)
		}
	}
	return applied
}

func upgrade(ctx context.Context, call *cli.Call, db *database.DB, before *migrate.Status) error {
	record := system.Upgrade{ToVersion: version.Current, FromMigration: before.Kernel.Latest, StartedAt: clock.Now()}
	record.FromVersion, _ = system.LastUpgrade(ctx, db)
	call.Printf("\nApplying migrations...\n")
	failed := migrate.Run(ctx, db, call.App)
	ctx = context.WithoutCancel(ctx)
	after, err := migrate.Inspect(ctx, db, call.App)
	if err != nil {
		after = before
	}
	record.ToMigration, record.Applied = after.Kernel.Latest, appliedBetween(before, after)
	if failed != nil {
		problem := fault.From(failed).Error()
		record.Problem = &problem
	}
	recorded, err := record.Record(ctx, db)
	if failed != nil {
		fmt.Fprintf(os.Stderr, "\nUpgrade FAILED: %s\n", failed)
		if len(record.Applied) > 0 {
			fmt.Fprintf(os.Stderr, "Migrations applied before the failure: %s\n", strings.Join(record.Applied, ", "))
		}
		fmt.Fprintf(os.Stderr, "\n%s\n", recovery)
		return cli.ErrReported
	}
	from := "unknown version"
	if record.FromVersion != nil {
		from = *record.FromVersion
	}
	call.Printf("\nUpgrade finished: %d migration(s) applied (%s -> %s).\n", len(record.Applied), from, version.Current)
	if err != nil || !recorded {
		call.Printf("Warning: the upgrade could not be recorded in system_upgrades.\n")
	}
	call.Printf("Start (or restart) `aphel serve` and `aphel worker`, then check /_aphel/health/ready.\n")
	return nil
}
