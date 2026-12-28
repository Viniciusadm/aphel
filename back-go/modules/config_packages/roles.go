package config_packages

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/administration"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/payload"
	"aphel/portable"
	"aphel/text"
)

const (
	rolesKey         = configuration.RolesSection
	roleItem         = "role"
	mostPackageRoles = 50
	codeInvalidName  = "invalid_name"
	codeNameRepeated = "duplicated_name"
	declaredTwice    = "is declared more than once"
)

type packageRole struct {
	_      payload.Strict
	Key    string            `json:"key"`
	Name   *string           `json:"name,omitempty"`
	Grants map[string]string `json:"grants,default"`
}

var rolesSection = &portable.Section[[]packageRole]{Name: rolesKey, Place: 4, Read: readRoles, Check: checkRoles, Steps: roleSteps}

func readRoles(ctx context.Context) (any, error) {
	known, err := administration.AllRoles(ctx)
	var written []packageRole
	for _, role := range known {
		if role.Administers() {
			continue
		}
		grants := make(map[string]string, len(role.Grants))
		for _, grant := range role.Grants {
			grants[string(grant.Permission)] = string(grant.Scope)
		}
		written = append(written, packageRole{Key: role.Key, Name: &role.Name, Grants: grants})
	}
	if len(written) == 0 {
		return nil, err
	}
	return written, err
}

func roleWithKey(known []administration.Role, key string) *administration.Role {
	place := slices.IndexFunc(known, func(role administration.Role) bool { return role.Key == key })
	if place < 0 {
		return nil
	}
	return &known[place]
}

func checkRoles(ctx context.Context, _ *configuration.Package, declared []packageRole, issues *portable.Issues) error {
	if len(declared) > mostPackageRoles {
		issues.Add("", "too_many_roles", fmt.Sprintf("a package can have at most %d roles", mostPackageRoles))
	}
	catalog, err := administration.OrganizationCatalog(ctx)
	if err != nil {
		return err
	}
	permissions := make(map[string]bool, len(catalog))
	for _, known := range catalog {
		permissions[string(known.Permission)] = true
	}
	known, err := administration.AllRoles(ctx)
	if err != nil {
		return err
	}
	keys, names := map[string]bool{}, map[string]bool{}
	for index, role := range declared {
		path := strconv.Itoa(index)
		issues.Key(role.Key, path+".key", keys)
		current := roleWithKey(known, role.Key)
		if administration.ReservedRoleKey(role.Key) || current != nil && current.Administers() {
			issues.Add(path+".key", "role_locked", "the administrator role cannot be changed by a package")
		}
		checkRoleName(role.Name, current == nil, path+".name", names, issues)
		for _, permission := range sorted(role.Grants) {
			if !slices.Contains(administration.Reach("").Choices(), role.Grants[permission]) {
				issues.Add(path+".grants."+permission, "invalid_scope", "use own, team or organization")
			}
			if !permissions[permission] {
				issues.Add(path+".grants."+permission, "unknown_permission", "is not a permission of this organization; enable the module that provides it")
			}
		}
	}
	return nil
}

func checkRoleName(name *string, isNew bool, path string, names map[string]bool, issues *portable.Issues) {
	if name == nil {
		if isNew {
			issues.Add(path, "name_required", "a new role needs a name")
		}
		return
	}
	folded := text.Fold(strings.TrimSpace(*name))
	switch {
	case !administration.ValidName(*name):
		issues.Add(path, codeInvalidName, administration.NameProblem)
	case names[folded]:
		issues.Add(path, codeNameRepeated, declaredTwice)
	default:
		names[folded] = true
	}
}

func (r *packageRole) grants(catalog []access.Definition) []administration.Grant {
	written := make([]administration.Grant, 0, len(r.Grants))
	for _, permission := range sorted(r.Grants) {
		reach := administration.Reach(r.Grants[permission])
		if !slices.Contains(reach.Choices(), string(reach)) {
			reach = administration.Reach(access.Organization.String())
		}
		written = append(written, administration.Grant{Permission: access.Permission(permission), Scope: reach})
	}
	return administration.KnownGrants(catalog, written)
}

func scopeOf(grants []administration.Grant, permission access.Permission) any {
	for _, grant := range grants {
		if grant.Permission == permission {
			return string(grant.Scope)
		}
	}
	return nil
}

func mergedGrants(current, overrides []administration.Grant) []administration.Grant {
	merged := slices.DeleteFunc(slices.Clone(current), func(grant administration.Grant) bool { return scopeOf(overrides, grant.Permission) != nil })
	merged = append(merged, overrides...)
	slices.SortFunc(merged, func(left, right administration.Grant) int {
		return strings.Compare(string(left.Permission), string(right.Permission))
	})
	return merged
}

func roleSteps(ctx context.Context, _ *configuration.Package, declared []packageRole, _ time.Time) ([]portable.Step, error) {
	catalog, err := administration.OrganizationCatalog(ctx)
	if err != nil {
		return nil, err
	}
	known, err := administration.AllRoles(ctx)
	if err != nil {
		return nil, err
	}
	steps := make([]portable.Step, len(declared))
	for index := range declared {
		steps[index] = declared[index].step(known, catalog)
	}
	return steps, nil
}

func (r *packageRole) step(known []administration.Role, catalog []access.Definition) portable.Step {
	current, overrides := roleWithKey(known, r.Key), r.grants(catalog)
	isNew := current == nil
	wanted := &administration.Role{ID: clock.NewID(), Key: r.Key, Name: r.Key}
	if !isNew {
		copied := *current
		wanted = &copied
	}
	if r.Name != nil && administration.ValidName(*r.Name) {
		wanted.Name = strings.TrimSpace(*r.Name)
	}
	var changes []configuration.Change
	if isNew {
		changes = append(changes, configuration.Change{Property: "name", Proposed: wanted.Name})
	} else if current.Name != wanted.Name {
		changes = append(changes, configuration.Change{Property: "name", Current: current.Name, Proposed: wanted.Name})
	}
	for _, grant := range overrides {
		before := scopeOf(wanted.Grants, grant.Permission)
		if before != string(grant.Scope) {
			changes = append(changes, configuration.Change{Property: string(grant.Permission), Current: before, Proposed: string(grant.Scope)})
		}
	}
	item := configuration.NewItem(rolesKey, roleItem, r.Key, wanted.Name)
	taken := slices.ContainsFunc(known, func(role administration.Role) bool {
		return role.Key != r.Key && text.Fold(role.Name) == text.Fold(wanted.Name)
	})
	switch {
	case taken && (isNew || current.Name != wanted.Name):
		item = item.Conflicting(changes, "role_name_taken", "the organization already has another role named "+wanted.Name, false)
	case isNew:
		item = item.Created(changes)
	default:
		item = item.Compared(changes)
	}
	wanted.Grants = mergedGrants(wanted.Grants, overrides)
	return portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		return administration.StoreRole(ctx, tx, wanted, isNew)
	}}
}
