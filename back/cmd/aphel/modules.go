package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"aphel/cli"
	"aphel/clock"
	"aphel/database"
	"aphel/doctor"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/migrate"
	"aphel/modadmin"
	"aphel/module"
	"aphel/record"
)

var (
	modulesCommand = cli.Command{
		Name: "modules list", Reach: cli.OneTenant,
		About:   "List the modules compiled into this build, in load order",
		Prepare: cli.Plain(listModules),
	}

	modulesDoctorCommand = cli.Command{
		Name: "modules doctor", Reach: cli.OneTenant,
		About:   "Show what each module contributes (routes, hooks, permissions, worker) and the conflicts between modules",
		Prepare: cli.Plain(examineModules),
	}

	uninstallCommand = cli.Command{
		Name: "modules uninstall", Reach: cli.OneTenant, Arguments: []string{"<key>"},
		About: "Disable a module and run its uninstall step; --purge also removes its data",
		Prepare: func(flags *flag.FlagSet) cli.Runner {
			purge := flags.Bool("purge", false, "Export the data of the module to a JSON file and then remove it (tables, settings and secrets)")
			return func(ctx context.Context, call *cli.Call) error { return uninstall(ctx, call, *purge) }
		},
	}
)

func inventories(ctx context.Context, call *cli.Call) (found map[string]migrate.Inventory, known bool, err error) {
	compiled := migrate.Compiled(call.App)
	if call.Settings.DatabaseURL != "" || call.Settings.MultiTenant() {
		address, err := call.Address(ctx)
		if err != nil {
			return nil, false, err
		}
		if db, err := doctor.Connect(ctx, address); err != nil {
			fmt.Fprintln(os.Stderr, "could not connect to the database:", err)
		} else {
			defer db.Close()
			installed, err := migrate.Installed(ctx, db, call.App)
			if known = err == nil; known {
				compiled = installed
			} else {
				fmt.Fprintln(os.Stderr, "could not read the enabled modules:", err)
			}
		}
	}
	found = make(map[string]migrate.Inventory, len(compiled))
	for _, one := range compiled {
		found[one.Key] = one
	}
	return found, known, nil
}

func dependencies(declared module.Module) string {
	parts := make([]string, 0, len(declared.Requires)+len(declared.After))
	for _, key := range declared.Requires {
		parts = append(parts, key+" *")
	}
	for _, key := range declared.After {
		parts = append(parts, key+" (optional)")
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

func listModules(ctx context.Context, call *cli.Call) error {
	found, known, err := inventories(ctx, call)
	if err != nil {
		return err
	}
	const line = "%-14s %-10s %-9s %-9s %-26s %s\n"
	call.Printf(line, "KEY", "VERSION", "REQUIRED", "ENABLED", "COMPATIBILITY", "DEPENDENCIES")
	word := map[bool]string{true: "yes", false: "no"}
	for _, declared := range call.App.Modules() {
		one := found[declared.Key]
		enabled := "?"
		if known {
			enabled = word[one.Enabled]
		}
		call.Printf(line, one.Key, one.Version, word[declared.Required], enabled, one.Compatibility, dependencies(declared))
	}
	return nil
}

func examineModules(ctx context.Context, call *cli.Call) error {
	found, known, err := inventories(ctx, call)
	if err != nil {
		return err
	}
	owners := map[string][]string{}
	for _, declared := range call.App.Modules() {
		one, state := found[declared.Key], "unknown"
		switch {
		case declared.Required:
			state = "required"
		case one.Enabled:
			state = "enabled"
		case known:
			state = "disabled"
		}
		call.Printf("%s %s [%s, %s] depends on: %s\n", one.Key, one.Version, state, one.Compatibility, dependencies(declared))
		describeModule(call, declared, owners)
	}
	var conflicts []string
	for _, name := range slices.Sorted(maps.Keys(owners)) {
		if modules := owners[name]; len(modules) > 1 {
			conflicts = append(conflicts, fmt.Sprintf("%s registered %d times by %s (the last one wins)", name, len(modules), strings.Join(modules, ", ")))
		}
	}
	if len(conflicts) == 0 {
		call.Printf("\nconflicts: none\n")
		return nil
	}
	call.Printf("\nconflicts (%d):\n  %s\n", len(conflicts), strings.Join(conflicts, "\n  "))
	return nil
}

func describeModule(call *cli.Call, declared module.Module, owners map[string][]string) {
	section := func(title string, lines []string) {
		if len(lines) > 0 {
			call.Printf("  %s (%d):\n    %s\n", title, len(lines), strings.Join(lines, "\n    "))
		}
	}
	var hooks, extensions, entities, permissions, events, consumers, schedules []string
	for _, extension := range declared.Extensions {
		if known, is := extension.(record.Hooks); is {
			covered := "every record type"
			if len(known.Types) > 0 {
				covered = strings.Join(known.Types, ", ")
			}
			hooks = append(hooks, fmt.Sprintf("%s (priority %d)", covered, known.Priority))
			continue
		}
		extensions = append(extensions, fmt.Sprintf("%T", extension))
	}
	for _, entity := range declared.Entities {
		entities = append(entities, entity.Type)
	}
	for _, definition := range declared.Permissions {
		line := string(definition.Permission)
		if len(definition.Roles) > 0 {
			line += " → " + strings.Join(definition.Roles, ", ")
		}
		permissions = append(permissions, line)
	}
	for _, event := range declared.Public {
		events = append(events, event.Type)
	}
	work := slices.Sorted(maps.Keys(declared.Jobs))
	for _, consumer := range declared.Consumers {
		consumers = append(consumers, consumer.Name)
		owners["consumer "+consumer.Name] = append(owners["consumer "+consumer.Name], declared.Key)
	}
	for _, schedule := range declared.Schedules {
		schedules = append(schedules, schedule.Kind+" ("+schedule.Cron+")")
		owners["schedule "+schedule.Kind] = append(owners["schedule "+schedule.Kind], declared.Key)
	}
	for _, kind := range work {
		owners["job "+kind] = append(owners["job "+kind], declared.Key)
	}
	section("routes", routesOf(declared))
	section("hooks", hooks)
	section("record types", entities)
	section("extensions", extensions)
	section("permissions", permissions)
	section("public events", events)
	section("jobs", work)
	section("consumers", consumers)
	section("schedules", schedules)
}

func routesOf(declared module.Module) []string {
	if declared.Routes == nil {
		return nil
	}
	router := httpapi.NewRouter(nil)
	declared.Routes(httpapi.NewGroup(router, func(next httpapi.Handler) httpapi.Handler { return next }))
	var lines []string
	for path, methods := range router.Patterns() {
		mount := "api"
		if strings.HasPrefix(path, "/api/v1/public/") {
			mount = "public"
		}
		slices.Sort(methods)
		lines = append(lines, fmt.Sprintf("%s %s [%s]", strings.Join(methods, ","), path, mount))
	}
	slices.Sort(lines)
	return lines
}

func uninstall(ctx context.Context, call *cli.Call, purge bool) error {
	key := call.Argument()
	declared, known := call.App.Module(key)
	if !known {
		return fault.Newf(fault.Configuration, "", "unknown module %s", key)
	}
	if declared.Required {
		return fault.Newf(fault.Configuration, "", "the module %s is required by this build and cannot be uninstalled", key)
	}
	ctx, db, err := call.Open(ctx)
	if err != nil {
		return err
	}
	if _, err := modadmin.Disable(ctx, key); err != nil {
		return err
	}
	call.Printf("module %s disabled\n", key)
	if declared.Lifecycle.Uninstall != nil {
		if err := declared.Lifecycle.Uninstall(ctx); err != nil {
			return err
		}
	}
	if !purge {
		call.Printf("data kept; run `aphel modules uninstall %s --purge` to remove it\n", key)
		return nil
	}
	return removeData(ctx, call, db, key)
}

func removeData(ctx context.Context, call *cli.Call, db *database.DB, key string) error {
	export, err := modadmin.ExportData(ctx, key)
	if err != nil {
		return err
	}
	written, err := json.MarshalIndent(export.Data, "", "  ")
	if err != nil {
		return err
	}
	file := "aphel-module-" + key + "-" + time.Time(clock.Now()).Format("20060102150405") + ".json"
	if err := os.WriteFile(file, written, 0o600); err != nil {
		return err
	}
	call.Printf("data exported to %s\n", file)
	if _, err := modadmin.PurgeData(ctx, key, key); err != nil {
		return err
	}
	call.Printf("data of %s removed\n", key)
	return migrate.Forget(ctx, db, key)
}
