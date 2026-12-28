package main

import (
	"context"
	"flag"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"aphel/cli"
	"aphel/database"
	"aphel/fault"
	"aphel/installer"
	"aphel/migrate"
	"aphel/modadmin"
	"aphel/tenancy"
)

var (
	resettable = regexp.MustCompile(`^[A-Za-z0-9_$-]{1,64}$`)

	systemDatabases = []string{"mysql", "information_schema", "performance_schema", "sys"}
)

const confirmation = "Confirm permanent deletion by supplying the exact database name from DATABASE_URL"

var migrateCommand = cli.Command{
	Name: "migrate", Reach: cli.AllOrOne,
	About: "Apply pending database migrations and exit (with CONTROL_DATABASE_URL: the control database and every tenant, or only --tenant)",
	Prepare: cli.Plain(func(ctx context.Context, call *cli.Call) error {
		if call.Settings.MultiTenant() {
			control, err := call.Control(ctx)
			if err != nil {
				return err
			}
			return migrateTenants(ctx, call, control, call.Tenant)
		}
		return migrateOne(ctx, call)
	}),
}

func migrateOne(ctx context.Context, call *cli.Call) error {
	ctx, db, err := call.Open(ctx)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "running database migrations")
	if err := migrate.Run(ctx, db, call.App); err != nil {
		return err
	}
	slog.InfoContext(ctx, "database migrations are up to date")
	return nil
}

func migrateTenants(ctx context.Context, call *cli.Call, control *tenancy.Control, slug string) error {
	if slug != "" {
		if err := control.Migrate(ctx); err != nil {
			return err
		}
		one, err := control.Require(ctx, slug)
		if err != nil {
			return err
		}
		if err := control.MigrateTenant(ctx, one); err != nil {
			return err
		}
		call.Printf("Tenant %s migrated.\n", one.Slug)
		return nil
	}
	done, failed, err := control.MigrateAll(ctx)
	if err != nil {
		return err
	}
	call.Printf("Control database migrated; %d tenants migrated, %d failed.\n", done, failed)
	if failed > 0 {
		return fault.Newf(fault.Persistence, "", "%d tenants failed to migrate (see `aphel tenants list`)", failed)
	}
	return nil
}

var resetCommand = cli.Command{
	Name: "db reset", Reach: cli.OneCompany, Required: []string{"confirm"},
	About: "Delete all database data, recreate the database and apply migrations",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		confirm := flags.String("confirm", "", confirmation)
		return func(ctx context.Context, call *cli.Call) error {
			if err := recreate(ctx, call, *confirm); err != nil {
				return err
			}
			call.Printf("Database reset complete. Start Aphel and open /install to set up the company again.\n")
			return nil
		}
	},
}

func recreate(ctx context.Context, call *cli.Call, confirm string) error {
	address, err := call.Address(ctx)
	if err != nil {
		return err
	}
	name, err := database.NameOf(address)
	if err != nil {
		return err
	}
	switch {
	case name == "":
		return fault.New(fault.Configuration, "", "DATABASE_URL must specify a database name")
	case !resettable.MatchString(name):
		return fault.New(fault.Configuration, "", "database reset requires a name of at most 64 ASCII letters, digits, underscores, hyphens or dollar signs")
	case slices.Contains(systemDatabases, strings.ToLower(name)):
		return fault.New(fault.Configuration, "", "system databases cannot be reset")
	case confirm != name:
		return fault.Newf(fault.Validation, "", "reset refused: --confirm must match the configured database name (%s)", name)
	}
	slog.WarnContext(ctx, "permanently deleting and recreating the database", "database", name)
	err = database.Server(ctx, address, func(session *database.Session) error {
		if err := session.Script(ctx, "DROP DATABASE IF EXISTS "+database.Quote(name)); err != nil {
			return err
		}
		return session.Script(ctx, "CREATE DATABASE "+database.Quote(name))
	})
	if err != nil {
		return err
	}
	return migrateOne(ctx, call)
}

var freshCommand = cli.Command{
	Name: "db fresh", Reach: cli.OneCompany, Required: []string{"confirm"},
	About: "Reset the database, then install a default company with a default administrator",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		wanted := installer.Request{}
		confirm := flags.String("confirm", "", confirmation)
		everything := flags.Bool("all-modules", false, "Enable every compatible optional module")
		nothing := flags.Bool("no-modules", false, "Enable only the required modules (default)")
		flags.StringVar(&wanted.Organization, "company", "Aphel", "Company name")
		flags.StringVar(&wanted.AdminName, "admin-name", "Administrador", "Administrator name")
		flags.StringVar(&wanted.AdminEmail, "email", "admin@aphel.local", "Administrator email")
		flags.StringVar(&wanted.Password, "password", "aphel1234", "Administrator password")
		regional(flags, &wanted)
		return func(ctx context.Context, call *cli.Call) error {
			if *everything && *nothing {
				return fault.New(fault.Validation, "", "--all-modules cannot be used with --no-modules")
			}
			return fresh(ctx, call, wanted, *confirm, *everything)
		}
	},
}

func regional(flags *flag.FlagSet, wanted *installer.Request) {
	flags.StringVar(&wanted.Timezone, "timezone", "America/Sao_Paulo", "Time zone")
	flags.StringVar(&wanted.Currency, "currency", "BRL", "ISO currency code")
	flags.StringVar(&wanted.Locale, "locale", "pt-BR", "Locale (pt-BR or en)")
}

func fresh(ctx context.Context, call *cli.Call, wanted installer.Request, confirm string, everything bool) error {
	if err := recreate(ctx, call, confirm); err != nil {
		return err
	}
	var skipped []string
	for _, declared := range call.App.Modules() {
		switch {
		case !everything || declared.Required:
		case modadmin.Unconfigured(declared):
			skipped = append(skipped, declared.Key)
		default:
			wanted.Modules = append(wanted.Modules, declared.Key)
		}
	}
	ctx, _, err := call.Open(ctx)
	if err != nil {
		return err
	}
	email, err := installer.Install(ctx, wanted)
	if err != nil {
		return err
	}
	call.Printf("Company \"%s\" installed with %d optional modules enabled.\nLogin: %s / %s\n", wanted.Organization, len(wanted.Modules), email, wanted.Password)
	if len(skipped) > 0 {
		call.Printf("Skipped (required settings with no default): %s\n", strings.Join(skipped, ", "))
	}
	return nil
}
