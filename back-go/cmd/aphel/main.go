package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"aphel/config"
	"aphel/database"
	"aphel/httpapi"
	"aphel/module"
	"aphel/modules"
	"aphel/server"
	"aphel/tenant"
)

const connections = 10

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, arguments []string) error {
	settings, err := config.FromEnvironment()
	if err != nil {
		return err
	}
	command := "serve"
	if len(arguments) > 0 {
		command = arguments[0]
	}
	switch command {
	case "serve":
		return opened(ctx, settings, serve)
	case "worker":
		return opened(ctx, settings, work)
	}
	return fmt.Errorf("unknown command %q", command)
}

func opened(ctx context.Context, settings config.Config, command func(context.Context, config.Config, *module.App, *tenant.Tenant) error) error {
	if settings.DatabaseURL == "" {
		return errors.New("DATABASE_URL is not configured")
	}
	db, err := database.Open(ctx, settings.DatabaseURL, connections)
	if err != nil {
		return err
	}
	defer db.Close()
	app, err := module.NewApp(modules.All()...)
	if err != nil {
		return err
	}
	return command(ctx, settings, app, tenant.New("", db))
}

func serve(ctx context.Context, settings config.Config, app *module.App, current *tenant.Tenant) error {
	running := &server.Server{
		App:     app,
		Proxies: httpapi.ParseProxies(os.Getenv("HTTP_TRUSTED_PROXIES")),
		Tenant:  server.Single(current),
	}
	slog.Info("backend listening", "address", settings.Address)
	return running.Run(ctx, settings.Address)
}

func work(ctx context.Context, settings config.Config, app *module.App, current *tenant.Tenant) error {
	worker, err := app.Worker(settings.Worker)
	if err != nil {
		return err
	}
	return worker.Run(module.With(tenant.With(ctx, current), app))
}
