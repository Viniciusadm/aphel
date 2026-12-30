package migrate

import (
	"context"
	"fmt"
	"slices"

	"aphel/database"
	"aphel/module"
)

type Entry struct {
	Version     int64  `json:"version"`
	Description string `json:"description"`
}

type KernelStatus struct {
	Known   int     `json:"known"`
	Applied int     `json:"applied"`
	Latest  *int64  `json:"latest_applied"`
	Pending []Entry `json:"pending"`
	Failed  []Entry `json:"failed"`
	Unknown []Entry `json:"unknown_applied"`
}

type ModuleStatus struct {
	Inventory
	Oldest  string  `json:"min_aphel_version"`
	Applied int     `json:"applied"`
	Pending []Entry `json:"pending"`
	Changed []Entry `json:"changed"`
}

type Inventory struct {
	Key           string  `json:"key"`
	Name          string  `json:"name"`
	Version       string  `json:"version"`
	Compatibility string  `json:"compatibility"`
	Detail        *string `json:"compatibility_detail"`
	Enabled       bool    `json:"enabled"`
}

type Status struct {
	PendingTotal int            `json:"pending_total"`
	Problems     []string       `json:"problems"`
	Kernel       KernelStatus   `json:"core"`
	Modules      []ModuleStatus `json:"modules"`
}

func Inspect(ctx context.Context, db *database.DB, app *module.App) (*Status, error) {
	existing, err := database.All(ctx, db, database.Value[string], "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() "+
		"AND table_name IN ('_sqlx_migrations', 'module_migrations', 'installed_modules')")
	if err != nil {
		return nil, err
	}
	status := &Status{Problems: []string{}, Modules: []ModuleStatus{}}
	if status.Kernel, err = inspectKernel(ctx, db, slices.Contains(existing, "_sqlx_migrations")); err != nil {
		return nil, err
	}
	applied := map[moduleStep]string{}
	if slices.Contains(existing, "module_migrations") {
		if applied, err = appliedSteps(ctx, db); err != nil {
			return nil, err
		}
	}
	var enabled []string
	if slices.Contains(existing, "installed_modules") {
		if enabled, err = enabledKeys(ctx, db); err != nil {
			return nil, err
		}
	}
	for _, declared := range app.Modules() {
		status.Modules = append(status.Modules, inspectModule(declared, applied, enabled))
	}
	status.summarize()
	return status, nil
}

func enabledKeys(ctx context.Context, db *database.DB) ([]string, error) {
	return database.All(ctx, db, database.Value[string], "SELECT module_key FROM installed_modules WHERE enabled")
}

func inspectKernel(ctx context.Context, db *database.DB, exists bool) (KernelStatus, error) {
	status := KernelStatus{Known: len(Kernel), Pending: []Entry{}, Failed: []Entry{}, Unknown: []Entry{}}
	type row struct {
		Entry
		success bool
	}
	var applied []row
	if exists {
		var err error
		applied, err = database.All(ctx, db, func(stored database.Row) (found row, err error) {
			return found, stored.Scan(&found.Version, &found.Description, &found.success)
		}, "SELECT version, description, success FROM _sqlx_migrations ORDER BY version")
		if err != nil {
			return status, err
		}
	}
	for index := range applied {
		one := &applied[index]
		if !one.success {
			status.Failed = append(status.Failed, one.Entry)
			continue
		}
		status.Applied++
		status.Latest = &one.Version
		if !slices.ContainsFunc(Kernel, func(script Script) bool { return script.Version == one.Version }) {
			status.Unknown = append(status.Unknown, one.Entry)
		}
	}
	for _, script := range Kernel {
		if !slices.ContainsFunc(applied, func(one row) bool { return one.Version == script.Version }) {
			status.Pending = append(status.Pending, Entry{script.Version, script.Description})
		}
	}
	return status, nil
}

func describe(declared module.Module, enabled []string) Inventory {
	return Inventory{
		Key: declared.Key, Name: declared.Name, Version: declared.Release(),
		Compatibility: module.Compatible, Enabled: slices.Contains(enabled, declared.Key),
	}
}

func Installed(ctx context.Context, db *database.DB, app *module.App) ([]Inventory, error) {
	enabled, err := enabledKeys(ctx, db)
	if err != nil {
		return nil, err
	}
	return Compiled(app, enabled...), nil
}

func Compiled(app *module.App, enabled ...string) []Inventory {
	found := make([]Inventory, len(app.Modules()))
	for index, declared := range app.Modules() {
		found[index] = describe(declared, enabled)
	}
	return found
}

func inspectModule(declared module.Module, applied map[moduleStep]string, enabled []string) ModuleStatus {
	status := ModuleStatus{Inventory: describe(declared, enabled), Oldest: module.OldestSupported, Pending: []Entry{}, Changed: []Entry{}}
	for _, migration := range declared.Migrations {
		entry := Entry{int64(migration.Version), migration.Description}
		stored, known := applied[moduleStep{declared.Key, migration.Version}]
		if !known {
			status.Pending = append(status.Pending, entry)
			continue
		}
		status.Applied++
		if stored != Checksum(migration) {
			status.Changed = append(status.Changed, entry)
		}
	}
	return status
}

func (s *Status) summarize() {
	s.PendingTotal = len(s.Kernel.Pending)
	for _, entry := range s.Kernel.Failed {
		s.Problems = append(s.Problems, fmt.Sprintf("core migration %d (%s) is marked as failed", entry.Version, entry.Description))
	}
	for _, entry := range s.Kernel.Unknown {
		s.Problems = append(s.Problems, fmt.Sprintf("core migration %d (%s) is applied in the database but missing from this binary (database is newer than this version)", entry.Version, entry.Description))
	}
	for _, one := range s.Modules {
		s.PendingTotal += len(one.Pending)
		for _, entry := range one.Changed {
			s.Problems = append(s.Problems, fmt.Sprintf("module %s migration %d was changed after being applied", one.Key, entry.Version))
		}
	}
}
