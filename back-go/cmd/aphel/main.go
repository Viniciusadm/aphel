package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"aphel/cli"
	"aphel/module"
	"aphel/modules"
)

const misuse = 2

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:])
	if err == nil {
		return
	}
	if !errors.Is(err, cli.ErrReported) {
		fmt.Fprintln(os.Stderr, "Error:", err)
	}
	stop()
	if cli.Misused(err) {
		os.Exit(misuse)
	}
	os.Exit(1)
}

func run(ctx context.Context, arguments []string) error {
	app, err := module.NewApp(modules.All()...)
	if err != nil {
		return fmt.Errorf("the modules of this build could not be loaded: %w", err)
	}
	program := &cli.Program{App: app, Commands: append(commands(), module.Declared[cli.Command](app)...), Output: os.Stdout}
	return program.Run(ctx, arguments)
}

func commands() []cli.Command {
	return []cli.Command{
		serveCommand, workerCommand, migrateCommand,
		resetCommand, freshCommand,
		openapiCommand, entitySchemaCommand,
		generateKeyCommand, rotateCommand,
		doctorCommand, upgradeCommand, healthcheckCommand,
		modulesCommand, modulesDoctorCommand, uninstallCommand,
		mountsCommand,
		listTenantsCommand, createTenantCommand, suspendCommand, resumeCommand, deleteTenantCommand, migrateTenantsCommand,
		operatorCommand, tenancyCheckCommand,
		catalogCommand, probeCommand,
	}
}
