package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"

	"aphel/cli"
	"aphel/console"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/migrate"
	"aphel/module"
	"aphel/secrets"
	"aphel/server"
	"aphel/system"
	"aphel/tenancy"
	"aphel/tenant"
)

var serveCommand = cli.Command{
	Name:  "serve",
	About: "Start the HTTP server (default when no command is given)",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		withWorker := flags.Bool("with-worker", false, "Also run the job worker and scheduler in the same process")
		return func(ctx context.Context, call *cli.Call) error {
			if _, err := secrets.Installed(); err != nil {
				return err
			}
			if call.Settings.MultiTenant() {
				return serveMany(ctx, call, *withWorker)
			}
			return serveOne(ctx, call, *withWorker)
		}
	},
}

var workerCommand = cli.Command{
	Name:  "worker",
	About: "Run the background job worker and the job scheduler",
	Prepare: cli.Plain(func(ctx context.Context, call *cli.Call) error {
		if _, err := secrets.Installed(); err != nil {
			return err
		}
		if call.Settings.MultiTenant() {
			control, err := migratedControl(ctx, call)
			if err != nil {
				return err
			}
			return tenancy.RunWorkers(ctx, control, call.Settings.Worker)
		}
		ctx, err := migrated(ctx, call)
		if err != nil {
			return err
		}
		worker, err := newWorker(call)
		if err != nil {
			return err
		}
		return worker.Run(ctx)
	}),
}

func newWorker(call *cli.Call) (*jobs.Worker, error) {
	worker, err := call.App.Worker(call.Settings.Worker)
	if err == nil {
		worker.Beside = system.Beat
	}
	return worker, err
}

func migrated(ctx context.Context, call *cli.Call) (context.Context, error) {
	ctx, db, err := call.Open(ctx)
	if err != nil || !call.Settings.RunMigrations {
		return ctx, err
	}
	slog.InfoContext(ctx, "running database migrations")
	return ctx, migrate.Run(ctx, db, call.App)
}

func migratedControl(ctx context.Context, call *cli.Call) (*tenancy.Control, error) {
	control, err := call.Control(ctx)
	if err != nil || !call.Settings.RunMigrations {
		return control, err
	}
	slog.InfoContext(ctx, "running control and tenant database migrations")
	done, failed, err := control.MigrateAll(ctx)
	if err == nil {
		slog.InfoContext(ctx, "tenant migrations finished", "migrated", done, "failed", failed)
	}
	return control, err
}

func proxies() httpapi.Proxies { return httpapi.ParseProxies(os.Getenv("HTTP_TRUSTED_PROXIES")) }

func routes(call *cli.Call) http.Handler {
	return (&server.Server{App: call.App, Proxies: proxies()}).Handler()
}

func alongside(ctx context.Context, work func(context.Context) error) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if err := work(ctx); err != nil {
			slog.ErrorContext(ctx, "job worker stopped with an error", "error", err)
		}
	}()
	return func() {
		cancel()
		<-finished
	}
}

func serveOne(ctx context.Context, call *cli.Call, withWorker bool) error {
	current := tenant.New("", nil)
	if call.Settings.DatabaseURL == "" {
		slog.WarnContext(ctx, "DATABASE_URL not configured; API endpoints that require persistence will return configuration errors")
		if withWorker {
			slog.WarnContext(ctx, "--with-worker ignored: DATABASE_URL not configured")
		}
	} else {
		opened, err := migrated(ctx, call)
		if err != nil {
			return err
		}
		if current, err = tenant.From(opened); err != nil {
			return err
		}
		if withWorker {
			worker, err := newWorker(call)
			if err != nil {
				return err
			}
			defer alongside(module.With(tenant.With(ctx, current), call.App), worker.Run)()
		}
	}
	slog.InfoContext(ctx, "backend listening", "address", call.Settings.Address)
	return server.Run(ctx, call.Settings.Address, server.Alone(call.App, current, routes(call)))
}

func dispatcher(call *cli.Call, control *tenancy.Control, directory *tenancy.Directory, runtimes *tenancy.Runtimes) *tenancy.Dispatcher {
	found := &tenancy.Dispatcher{Directory: directory, Runtimes: runtimes, App: routes(call), Health: http.HandlerFunc(server.Health)}
	if host, valid := tenancy.NormalizeHost(call.Settings.Control.ConsoleHost); valid {
		screen := &console.Console{Control: control, Directory: directory, Runtimes: runtimes, Proxies: proxies(), Host: host}
		found.ConsoleHost, found.Console = host, server.SameSite(screen.Handler())
	}
	return found
}

func serveMany(ctx context.Context, call *cli.Call, withWorker bool) error {
	control, err := migratedControl(ctx, call)
	if err != nil {
		return err
	}
	directory, err := tenancy.Load(ctx, control)
	if err != nil {
		return err
	}
	runtimes := tenancy.NewRuntimes(control)
	defer runtimes.Clear()
	go directory.Follow(ctx, runtimes)
	if withWorker {
		defer alongside(ctx, func(ctx context.Context) error { return tenancy.RunWorkers(ctx, control, call.Settings.Worker) })()
	}
	slog.InfoContext(ctx, "backend listening", "address", call.Settings.Address, "companies", control.CountActive(ctx))
	return server.Run(ctx, call.Settings.Address, dispatcher(call, control, directory, runtimes).Handler())
}
