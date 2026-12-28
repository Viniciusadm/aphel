package main

import (
	"context"
	"flag"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/cli"
	"aphel/console"
	"aphel/fault"
	"aphel/installer"
	"aphel/tenancy"
)

const (
	slugArgument     = "<slug>"
	shortestPassword = 8
	megabyte         = 1 << 20
)

type tenantRunner func(ctx context.Context, call *cli.Call, control *tenancy.Control) error

func controlled(run tenantRunner) cli.Runner {
	return func(ctx context.Context, call *cli.Call) error {
		control, err := call.Control(ctx)
		if err != nil {
			return err
		}
		if err := control.Migrate(ctx); err != nil {
			return err
		}
		return run(ctx, call, control)
	}
}

var listTenantsCommand = cli.Command{
	Name: "tenants list", Reach: cli.ManyTenants,
	About:   "List the tenants of the control database with their hosts and state",
	Prepare: cli.Plain(controlled(listTenants)),
}

func listTenants(ctx context.Context, call *cli.Call, control *tenancy.Control) error {
	found, err := control.List(ctx)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		call.Printf("No tenants.\n")
	}
	for _, one := range found {
		size, hosts, migrated := "missing", []string{}, "never"
		if one.Bytes != nil {
			size = strconv.FormatUint(*one.Bytes/megabyte, 10) + " MB"
		}
		for _, host := range one.Hosts {
			if host.Primary {
				host.Host += " (primary)"
			}
			hosts = append(hosts, host.Host)
		}
		if len(hosts) == 0 {
			hosts = []string{"none"}
		}
		if one.MigratedAt != nil {
			migrated = one.MigratedAt.UTC().Format("2006-01-02T15:04:05.999999-07:00")
		}
		call.Printf("%s  [%s]  %s\n  database: %s (%s)\n  hosts: %s\n  migrated: %s\n",
			one.Slug, one.Status, one.Name, one.Database, size, strings.Join(hosts, ", "), migrated)
		if one.LastError != nil {
			call.Printf("  last error: %s\n", *one.LastError)
		}
	}
	return nil
}

var createTenantCommand = cli.Command{
	Name: "tenants create", Reach: cli.ManyTenants, Required: []string{"slug", "name", "host", "admin-email", "admin-name"},
	About: "Create a tenant: register it, create and migrate its database, install the organization and activate it",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		wanted, install, hosts, modules := tenancy.Registration{}, installer.Request{}, cli.Texts{}, cli.Texts{}
		flags.StringVar(&wanted.Slug, "slug", "", "Short identifier: 3 to 40 lowercase letters, digits or hyphens")
		flags.StringVar(&wanted.Name, "name", "", "Organization name")
		flags.Var(&hosts, "host", "Host served for this tenant, without port; repeat for more hosts, the first is the primary")
		flags.StringVar(&install.AdminEmail, "admin-email", "", "Email of the first administrator")
		flags.StringVar(&install.AdminName, "admin-name", "", "Name of the first administrator")
		blueprint := flags.String("blueprint", "", "Blueprint key, as offered by the installer")
		flags.Var(&modules, "module", "Optional module to enable; repeat for more modules")
		address := flags.String("public-url", "", "Public address used in email links (default: https:// plus the primary host)")
		regional(flags, &install)
		return controlled(func(ctx context.Context, call *cli.Call, control *tenancy.Control) error {
			wanted.Hosts, install.Organization, install.Modules = hosts, wanted.Name, modules
			if *blueprint != "" {
				var business any = map[string]any{"business_type": *blueprint}
				install.Business = &business
			}
			if primary, valid := tenancy.NormalizeHost(hosts[0]); valid && *address == "" {
				*address = "https://" + primary
			}
			if *address != "" {
				install.BaseURL = address
			}
			return createTenant(ctx, call, control, wanted, &install)
		})
	},
}

func createTenant(ctx context.Context, call *cli.Call, control *tenancy.Control, wanted tenancy.Registration, install *installer.Request) (err error) {
	if install.Password, err = cli.ReadPassword("Administrator password: "); err != nil {
		return err
	}
	if utf8.RuneCountInString(install.Password) < shortestPassword {
		return fault.Newf(fault.Validation, "", "the administrator password needs at least %d characters", shortestPassword)
	}
	one, err := control.Register(ctx, tenancy.Actor{}, wanted)
	if err != nil {
		return err
	}
	if err := control.Provision(ctx, one, install); err != nil {
		return err
	}
	listed := ""
	if call.Settings.Control.ConsoleHost != "" {
		listed = "; it is listed in the console"
	}
	call.Printf("Tenant %s created on database %s%s.\n", one.Slug, one.Database, listed)
	return nil
}

func moving(name, about, done string, move func(*tenancy.Control, context.Context, tenancy.Actor, string) error) cli.Command {
	return cli.Command{
		Name: name, About: about, Reach: cli.ManyTenants, Arguments: []string{slugArgument},
		Prepare: cli.Plain(controlled(func(ctx context.Context, call *cli.Call, control *tenancy.Control) error {
			if err := move(control, ctx, tenancy.Actor{}, call.Argument()); err != nil {
				return err
			}
			call.Printf("Tenant %s %s.\n", call.Argument(), done)
			return nil
		})),
	}
}

var (
	suspendCommand = moving("tenants suspend", "Stop serving a tenant and its jobs; its data is kept", "suspended", (*tenancy.Control).Suspend)
	resumeCommand  = moving("tenants resume", "Serve a suspended tenant again", "resumed", (*tenancy.Control).Resume)
)

var deleteTenantCommand = cli.Command{
	Name: "tenants delete", Reach: cli.ManyTenants, Arguments: []string{slugArgument}, Required: []string{"confirm"},
	About: "Export a tenant, then delete its files, its database and its registration",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		confirm := flags.String("confirm", "", "Confirm the permanent deletion by repeating the slug")
		export := flags.String("export", "", "Path of the export zip to write first")
		without := flags.Bool("no-export", false, "Delete without writing an export")
		return controlled(func(ctx context.Context, call *cli.Call, control *tenancy.Control) error {
			slug := call.Argument()
			switch {
			case *confirm != slug:
				return fault.New(fault.Validation, "", "deletion refused: --confirm must repeat the tenant slug")
			case *export != "" && *without:
				return fault.New(fault.Validation, "", "--export cannot be used with --no-export")
			case *export == "" && !*without:
				return fault.New(fault.Validation, "", "pass --export <zip> to keep a copy of the tenant, or --no-export to delete without one")
			}
			one, err := control.BeginDeletion(ctx, tenancy.Actor{}, slug, *export)
			if err != nil {
				return err
			}
			removed, err := control.Delete(ctx, tenancy.Actor{}, one, *export)
			if err != nil {
				return err
			}
			if *export != "" {
				call.Printf("Tenant %s exported to %s.\n", slug, *export)
			}
			call.Printf("Tenant %s deleted (%d stored files removed, database %s dropped).\n", slug, removed, one.Database)
			return nil
		})
	},
}

var migrateTenantsCommand = cli.Command{
	Name: "tenants migrate", Reach: cli.ManyTenants, Arguments: []string{"[slug]"},
	About: "Apply pending migrations to the control database and to one or every tenant",
	Prepare: cli.Plain(func(ctx context.Context, call *cli.Call) error {
		control, err := call.Control(ctx)
		if err != nil {
			return err
		}
		return migrateTenants(ctx, call, control, call.Argument())
	}),
}

var operatorCommand = cli.Command{
	Name: "console create-operator", Reach: cli.ManyTenants, Required: []string{"email"},
	About: "Create an active console operator; the password is read without echo",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		email := flags.String("email", "", "Operator email, used to sign in")
		name := flags.String("name", "", "Name shown in the console (default: the part of the email before @)")
		return controlled(func(ctx context.Context, call *cli.Call, control *tenancy.Control) error {
			if *name == "" {
				*name, _, _ = strings.Cut(*email, "@")
			}
			password, err := cli.ReadPassword("Operator password: ")
			if err != nil {
				return err
			}
			again, err := cli.ReadPassword("Repeat the password: ")
			if err != nil {
				return err
			}
			if password != again {
				return fault.New(fault.Validation, "", "the passwords do not match")
			}
			operator, err := console.CreateOperator(ctx, control.DB, *email, *name, password)
			if err != nil {
				return err
			}
			control.Audit(ctx, tenancy.Actor{}, "operator.created", nil, tenancy.Details{"operator_id": operator.ID, "email": operator.Email})
			call.Printf("Operator %s created.\n", operator.Email)
			return nil
		})
	},
}

var tenancyCheckCommand = cli.Command{
	Name: "tenancy-check", Reach: cli.ManyTenants,
	About: "Create two throwaway tenants, check that neither reaches the other's data, then delete them",
	Prepare: cli.Plain(controlled(func(ctx context.Context, call *cli.Call, control *tenancy.Control) error {
		return checkIsolation(ctx, call, control)
	})),
}
