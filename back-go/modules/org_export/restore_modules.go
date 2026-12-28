package org_export

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"aphel/access"
	"aphel/administration"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/installer"
	"aphel/modadmin"
	"aphel/module"
	"aphel/payload"
	"aphel/portable"
	"aphel/tenant"
)

const (
	packagesModule = "config_packages"
	exportsModule  = "org_export"
)

func enabledModules(ctx context.Context) ([]string, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	return state.Modules, nil
}

func (r *restoring) readPackage() error {
	return r.document(packageFile, &r.packaged)
}

func (r *restoring) sections() map[string]any {
	found, _ := r.packaged["sections"].(map[string]any)
	return found
}

func sectionOwners(app *module.App) map[string]string {
	owners := map[string]string{configuration.RolesSection: packagesModule, configuration.TeamsSection: packagesModule, portable.FieldsSection: packagesModule}
	for _, declared := range app.Modules() {
		for _, extension := range declared.Extensions {
			if section, declares := extension.(configuration.Section); declares {
				owners[section.Key()] = declared.Key
			}
		}
	}
	return owners
}

func (r *restoring) modules(ctx context.Context) ([]*modadmin.Prepared, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	wanted, err := enabledModules(ctx)
	if err != nil {
		return nil, err
	}
	wanted = append(slices.Clone(wanted), exportsModule)
	if r.packaged != nil {
		wanted = append(wanted, packagesModule)
	}
	if r.content.Modules != nil {
		wanted = append(wanted, r.content.Modules...)
	} else {
		r.report.warn("manifest.json does not list the modules of the source; only the ones with content were enabled")
		implied, err := r.implied(access.With(ctx, access.System()), app)
		if err != nil {
			return nil, err
		}
		wanted = append(wanted, implied...)
	}
	modules, left, err := installer.Usable(app, wanted)
	for _, key := range left {
		r.report.warn("module %s could not be enabled here; install it or fill in its settings and enable it", key)
	}
	return modules, err
}

func (r *restoring) configures(ctx context.Context, section configuration.Section) (bool, error) {
	archived, present := r.sections()[section.Key()]
	if entries, listed := archived.([]any); !present || listed && len(entries) == 0 {
		return false, nil
	}
	content, err := section.Export(ctx)
	if fault.Is(err, configuration.CodeKeysUnavailable) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	var initial any
	err = payload.Convert(content, &initial)
	return !reflect.DeepEqual(initial, archived), err
}

func (r *restoring) implied(ctx context.Context, app *module.App) ([]string, error) {
	var wanted []string
	tables := map[string]string{}
	for _, declared := range app.Modules() {
		for _, table := range declared.Tables {
			tables[table] = declared.Key
		}
		for _, extension := range declared.Extensions {
			section, declares := extension.(configuration.Section)
			if !declares {
				continue
			}
			configures, err := r.configures(ctx, section)
			if err != nil {
				return nil, err
			}
			if configures {
				wanted = append(wanted, declared.Key)
			}
		}
	}
	for _, one := range r.content.Entries {
		if one.Name == nil || one.Count == 0 {
			continue
		}
		switch one.Kind {
		case recordsEntry:
			if entity, known := app.Entity(*one.Name); known {
				wanted = append(wanted, entity.Module)
			}
		case datasetEntry:
			wanted = append(wanted, tables[*one.Name])
		}
	}
	return slices.DeleteFunc(wanted, func(key string) bool { return key == "" }), nil
}

func permissionsOf(catalog []access.Definition) map[string]bool {
	known := make(map[string]bool, len(catalog))
	for _, one := range catalog {
		known[string(one.Permission)] = true
	}
	return known
}

func grantable(roles []any, known map[string]bool) []any {
	kept := make([]any, len(roles))
	for index := range roles {
		kept[index] = roles[index]
		role, _ := roles[index].(map[string]any)
		grants, granted := role["grants"].(map[string]any)
		if !granted {
			continue
		}
		copied, allowed := make(map[string]any, len(role)), map[string]any{}
		for key, value := range role {
			copied[key] = value
		}
		for permission, reach := range grants {
			if known[permission] {
				allowed[permission] = reach
			}
		}
		copied["grants"], kept[index] = allowed, copied
	}
	return kept
}

func (r *restoring) restoreRoles(ctx context.Context) error {
	catalog, err := administration.OrganizationCatalog(ctx)
	if err != nil {
		return err
	}
	stored, err := administration.AllRoles(ctx)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	declared, _ := r.sections()[configuration.RolesSection].([]any)
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for _, one := range declared {
			role, _ := one.(map[string]any)
			grants, granted := role["grants"].(map[string]any)
			at := slices.IndexFunc(stored, func(known administration.Role) bool { return known.Key == role["key"] })
			if at < 0 || !granted || stored[at].Administers() {
				continue
			}
			wanted := r.grants(catalog, grants)
			if slices.Equal(inOrder(stored[at].Grants), inOrder(wanted)) {
				continue
			}
			stored[at].Grants = wanted
			if err := administration.StoreRole(ctx, tx, &stored[at], false); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *restoring) grants(catalog []access.Definition, archived map[string]any) []administration.Grant {
	known, written := permissionsOf(catalog), []administration.Grant{}
	for permission, reach := range archived {
		scope, _ := reach.(string)
		if !known[permission] {
			r.report.warn("roles: the permission %s does not exist in the destination and was not granted", permission)
			continue
		}
		written = append(written, administration.Grant{Permission: access.Permission(permission), Scope: administration.Reach(scope)})
	}
	return administration.KnownGrants(catalog, written)
}

func inOrder(grants []administration.Grant) []administration.Grant {
	return slices.SortedFunc(slices.Values(grants), func(left, right administration.Grant) int {
		return strings.Compare(string(left.Permission), string(right.Permission))
	})
}
