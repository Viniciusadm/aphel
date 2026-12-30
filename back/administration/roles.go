package administration

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/module"
	"aphel/tenant"
	"aphel/text"
)

const (
	longestName    = 140
	longestRoleKey = 64
	keyAttempts    = 20
	reservedPrefix = "platform_"
	unnamedRole    = "role"

	nameProblem = "must have between 1 and 140 characters"
	keyProblem  = "must have up to 64 lowercase letters, digits or underscores and must not start with `platform_`"
)

var (
	roleKeyShape  = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
	unsafeForKeys = regexp.MustCompile(`[^a-z0-9]+`)
)

type Reach string

func (Reach) Choices() []string { return []string{"own", "team", "organization"} }

type CreateRoleRequest struct {
	Name        string  `json:"name"`
	Key         *string `json:"key"`
	Permissions []Grant `json:"permissions,default"`
}

type UpdateRoleRequest struct {
	Name        *string  `json:"name"`
	Key         *string  `json:"key"`
	Permissions *[]Grant `json:"permissions"`
}

type roleAnswer struct {
	ID         string       `json:"id"`
	Key        string       `json:"key"`
	Name       string       `json:"name"`
	System     bool         `json:"is_system"`
	Everything bool         `json:"grants_everything"`
	Members    int64        `json:"member_count"`
	Grants     []Grant      `json:"permissions"`
	UpdatedAt  clock.Moment `json:"updated_at"`
}

type catalogEntry struct {
	Permission   access.Permission   `json:"permission"`
	RecordScoped bool                `json:"record_scoped"`
	Level        access.Level        `json:"level"`
	Module       *string             `json:"module"`
	Label        *string             `json:"label"`
	Description  *string             `json:"description"`
	Area         *string             `json:"area"`
	Needs        []access.Permission `json:"needs"`
}

func (r *Role) administers() bool { return r.System && r.Key == access.AdminRole }

func organizationCatalog(ctx context.Context) ([]access.Definition, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return slices.Concat(app.Catalog(), scope.Extension), nil
}

func listPermissions(ctx context.Context) ([]catalogEntry, error) {
	if err := access.RequireAny(ctx, access.SettingsManage, access.UsersManage); err != nil {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	catalog, err := organizationCatalog(ctx)
	if err != nil {
		return nil, err
	}
	entries := []catalogEntry{}
	for _, known := range catalog {
		entry := catalogEntry{known.Permission, known.RecordScoped, cmp.Or(known.Level, known.Permission.Level()), nil, known.Label, known.Description, known.Area, append([]access.Permission{}, known.Needs...)}
		if owner := app.Owner(known.Permission); owner != "" {
			if !state.Enabled(owner) {
				continue
			}
			entry.Module = &owner
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func ordering(permission access.Permission) string {
	return strings.ReplaceAll(string(permission), "_", " ")
}

func describeRole(role *Role, catalog []access.Definition) roleAnswer {
	answer := roleAnswer{role.ID, role.Key, role.Name, role.System, role.administers(), role.Members, append([]Grant{}, role.Grants...), role.UpdatedAt}
	if answer.Everything {
		answer.Grants = []Grant{}
		for _, known := range catalog {
			answer.Grants = append(answer.Grants, Grant{known.Permission, Reach(access.Organization.String())})
		}
		return answer
	}
	slices.SortFunc(answer.Grants, func(a, b Grant) int { return cmp.Compare(ordering(a.Permission), ordering(b.Permission)) })
	return answer
}

func listRoles(ctx context.Context, page httpapi.Page) ([]roleAnswer, int, error) {
	if err := access.RequireAny(ctx, access.SettingsManage, access.UsersManage); err != nil {
		return nil, 0, err
	}
	catalog, err := organizationCatalog(ctx)
	if err != nil {
		return nil, 0, err
	}
	found, total, err := list(ctx, roles.Table, page, roleOrder)
	answers := make([]roleAnswer, len(found))
	for index := range found {
		answers[index] = describeRole(&found[index], catalog)
	}
	return answers, total, err
}

func findRole(ctx context.Context, id string) (*Role, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	role, err := roles.Table.Find(ctx, db, id)
	if err == nil && role == nil {
		err = fault.New(fault.NotFound, "role_not_found", "role was not found")
	}
	return role, err
}

func answerRole(ctx context.Context, role *Role, err error) (*roleAnswer, error) {
	if err != nil {
		return nil, err
	}
	catalog, err := organizationCatalog(ctx)
	if err != nil {
		return nil, err
	}
	answer := describeRole(role, catalog)
	return &answer, nil
}

func createRole(ctx context.Context, request CreateRoleRequest) (*Role, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	catalog, err := organizationCatalog(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	created := &Role{ID: clock.NewID(), Name: tidyName(request.Name, &problems)}
	if request.Key != nil {
		created.Key = strings.TrimSpace(*request.Key)
	}
	if created.Key != "" {
		checkRoleKey(created.Key, &problems)
	}
	created.Grants = tidyGrants(catalog, request.Permissions, &problems)
	if err := problems.Failure("invalid role"); err != nil {
		return nil, err
	}
	if created.Key, err = freeKey(ctx, created.Key, created.Name); err != nil {
		return nil, err
	}
	return created, roles.Create(ctx, created)
}

func updateRole(ctx context.Context, id string, expected *time.Time, request UpdateRoleRequest) (*Role, error) {
	current, err := findRole(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := roles.CheckVersion(expected, current); err != nil {
		return nil, err
	}
	updated, err := editedRole(ctx, *current, request)
	if err != nil {
		return nil, err
	}
	if updated.Key != current.Key {
		if _, err := freeKey(ctx, updated.Key, ""); err != nil {
			return nil, err
		}
	}
	if err := roles.Update(ctx, current, updated); err != nil {
		return nil, err
	}
	if *updated.regranted {
		scope, err := access.From(ctx)
		if err != nil {
			return nil, err
		}
		identity.RecordSecurity(ctx, identity.SecurityEvent{Kind: "permission_changed", Metadata: map[string]any{
			"change": "role_permissions", "role_id": updated.ID, "role_name": updated.Name, "actor_user_id": scope.UserID,
		}})
	}
	return updated, nil
}

func editedRole(ctx context.Context, updated Role, request UpdateRoleRequest) (*Role, error) {
	var problems fault.Problems
	regranted := request.Permissions != nil
	updated.regranted = &regranted
	if request.Name != nil {
		updated.Name = tidyName(*request.Name, &problems)
	}
	if request.Key != nil {
		if key := strings.TrimSpace(*request.Key); key != "" && key != updated.Key {
			if updated.System {
				return nil, systemRoleLocked()
			}
			checkRoleKey(key, &problems)
			updated.Key = key
		}
	}
	if regranted {
		if updated.administers() {
			return nil, systemRoleLocked()
		}
		catalog, err := organizationCatalog(ctx)
		if err != nil {
			return nil, err
		}
		updated.Grants = tidyGrants(catalog, *request.Permissions, &problems)
	}
	return &updated, problems.Failure("invalid role")
}

func deleteRole(ctx context.Context, id string) error {
	role, err := findRole(ctx, id)
	if err != nil {
		return err
	}
	if role.System {
		return systemRoleLocked()
	}
	if role.Members > 0 {
		return fault.New(fault.Conflict, "role_in_use", "the role is assigned to members of the organization")
	}
	return roles.Delete(ctx, role)
}

func tidyName(written string, problems *fault.Problems) string {
	name := strings.TrimSpace(written)
	if name == "" || utf8.RuneCountInString(name) > longestName {
		problems.Check("name", nameProblem)
	}
	return name
}

func checkRoleKey(key string, problems *fault.Problems) {
	if !roleKeyShape.MatchString(key) || strings.HasPrefix(key, reservedPrefix) {
		problems.Check("key", keyProblem)
	}
}

func tidyGrants(catalog []access.Definition, written []Grant, problems *fault.Problems) []Grant {
	seen := map[access.Permission]bool{}
	grants := []Grant{}
	for index, grant := range written {
		field := fmt.Sprintf("permissions[%d].permission", index)
		position := slices.IndexFunc(catalog, func(known access.Definition) bool { return known.Permission == grant.Permission })
		if position < 0 {
			problems.Check(field, "is not a known permission")
			continue
		}
		if seen[grant.Permission] {
			problems.Check(field, "is duplicated")
			continue
		}
		seen[grant.Permission] = true
		if !catalog[position].RecordScoped {
			grant.Scope = Reach(access.Organization.String())
		}
		grants = append(grants, grant)
	}
	return grants
}

func roleKeyOf(name string) string {
	key := strings.TrimLeft(unsafeForKeys.ReplaceAllString(text.Plain(name), "_"), "_")
	key = strings.Trim(key[:min(len(key), longestRoleKey)], "_")
	if strings.HasPrefix(key, reservedPrefix) {
		key = "role_" + key
	}
	return cmp.Or(key[:min(len(key), longestRoleKey)], unnamedRole)
}

func freeKey(ctx context.Context, wanted, name string) (string, error) {
	base, attempts := wanted, 1
	if wanted == "" {
		base, attempts = roleKeyOf(name), keyAttempts
	}
	taken, err := keysLike(ctx, base[:min(len(base), longestRoleKey-len("_20"))])
	if err != nil {
		return "", err
	}
	for attempt := range attempts {
		candidate := base
		if attempt > 0 {
			suffix := fmt.Sprintf("_%d", attempt+1)
			candidate = base[:min(len(base), longestRoleKey-len(suffix))] + suffix
		}
		if !taken[candidate] {
			return candidate, nil
		}
	}
	return "", fault.New(fault.Conflict, "role_key_taken", "another role already uses this key")
}

func systemRoleLocked() error {
	return fault.New(fault.Conflict, "system_role_locked", "system roles cannot be deleted, renamed by key or, for the administrator, have permissions changed")
}
