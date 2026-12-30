package main

import (
	"context"
	"fmt"
	"os"

	"aphel/cli"
	"aphel/fault"
	"aphel/module"
)

var probeCommand = cli.Command{
	Name: "probe", Offline: true,
	About: "Check the platform invariants of this build: record types, references and what each module checks about itself (no database)",
	Prepare: cli.Plain(func(_ context.Context, call *cli.Call) error {
		failures := recordProblems(call.App)
		for _, probe := range module.Declared[module.Probe](call.App) {
			failures = append(failures, probe(call.App)...)
		}
		if len(failures) == 0 {
			return nil
		}
		for _, failure := range failures {
			fmt.Fprintln(os.Stderr, "probe:", failure)
		}
		return fault.Newf(fault.Internal, "", "%d probe check(s) failed", len(failures))
	}),
}

func recordProblems(app *module.App) (failures []string) {
	registry := app.Records()
	report := func(format string, arguments ...any) { failures = append(failures, fmt.Sprintf(format, arguments...)) }
	for _, entity := range registry.All() {
		if app.Owner(entity.Read) == "" {
			report("registry: `%s` reads with an unregistered permission %s", entity.Name(), entity.Read)
		}
		if entity.Title != "" && entity.Field(entity.Title) == nil {
			report("query: `%s` has a title field `%s` that is not a system field", entity.Name(), entity.Title)
		}
		for _, reference := range entity.References {
			if entity.Field(reference.Field) == nil {
				report("references: `%s.%s` is not a system field", entity.Name(), reference.Field)
			}
			if reference.Target != "" && registry.Find(reference.Target) == nil {
				report("references: `%s.%s` points at the unregistered entity `%s`", entity.Name(), reference.Field, reference.Target)
			}
		}
	}
	return failures
}
