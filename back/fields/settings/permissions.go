package settings

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
)

const permissionsChanged = "field_permissions.updated"

type PermissionEntry struct {
	FieldID string `json:"field_id"`
	RoleID  string `json:"role_id"`
	Access  string `json:"access"`
}

type PermissionsRequest struct {
	Entries []PermissionEntry `json:"entries"`
}

type MatrixRole struct {
	ID           string `json:"id"`
	Key          string `json:"key"`
	Name         string `json:"name"`
	System       bool   `json:"is_system"`
	Configurable bool   `json:"is_configurable"`
}

type MatrixCell struct {
	RoleID string        `json:"role_id"`
	Access fields.Access `json:"access"`
}

type MatrixField struct {
	ID        string       `json:"id"`
	Key       string       `json:"key"`
	Label     string       `json:"label"`
	Type      string       `json:"field_type"`
	System    bool         `json:"is_system"`
	Required  bool         `json:"is_required"`
	Active    bool         `json:"is_active"`
	Personal  bool         `json:"is_personal"`
	Sensitive bool         `json:"is_sensitive"`
	Locked    bool         `json:"is_locked"`
	Access    []MatrixCell `json:"access"`
}

type Matrix struct {
	RecordType string        `json:"record_type"`
	Roles      []MatrixRole  `json:"roles"`
	Fields     []MatrixField `json:"fields"`
	UpdatedAt  *clock.Moment `json:"updated_at"`
}

type cell struct{ field, role string }

type cells map[cell]fields.Access

type grid struct {
	*managed
	roles   []MatrixRole
	stored  cells
	version *time.Time
}

func openGrid(ctx context.Context, kind string) (*grid, error) {
	m, err := manage(ctx, kind)
	if err != nil {
		return nil, err
	}
	g := &grid{managed: m, stored: cells{}}
	g.roles, err = database.All(ctx, m.db, func(row database.Row) (role MatrixRole, err error) {
		err = row.Scan(&role.ID, &role.Key, &role.Name, &role.System)
		role.Configurable = !(role.System && role.Key == access.AdminRole)
		return role, err
	}, "SELECT id, `key`, name, is_system FROM roles ORDER BY is_system DESC, created_at, name")
	if err != nil {
		return nil, err
	}
	return g, g.load(ctx)
}

func (g *grid) load(ctx context.Context) error {
	_, err := database.All(ctx, g.db, func(row database.Row) (at cell, err error) {
		var known fields.Access
		err = row.Scan(&at.field, &at.role, &known)
		g.stored[at] = known
		return at, err
	}, "SELECT field_id, role_id, access FROM field_permissions WHERE record_type = ?", g.set.Entity.Type)
	if err != nil {
		return err
	}
	g.version, err = database.First(ctx, g.db, database.Value[time.Time],
		"SELECT updated_at FROM field_permission_versions WHERE record_type = ?", g.set.Entity.Type)
	return err
}

func (g *grid) view() *Matrix {
	matrix := &Matrix{RecordType: g.set.Entity.Type, Roles: append([]MatrixRole{}, g.roles...), Fields: make([]MatrixField, len(g.set.Fields))}
	if g.version != nil {
		matrix.UpdatedAt = &clock.Moment{Time: *g.version}
	}
	byID := slices.SortedFunc(slices.Values(g.roles), func(left, right MatrixRole) int { return cmp.Compare(left.ID, right.ID) })
	for index := range g.set.Fields {
		known := &g.set.Fields[index]
		row := MatrixField{known.ID, known.Key, known.Label, string(known.Type), known.Definition.System, known.Required, known.Active,
			known.Personal, known.Sensitive, fields.LockedAccess(g.set.Entity, known), make([]MatrixCell, len(byID))}
		for place, role := range byID {
			granted := fields.Editable
			if !row.Locked && role.Configurable {
				granted = cmp.Or(g.stored[cell{known.ID, role.ID}], fields.Editable)
			}
			row.Access[place] = MatrixCell{role.ID, granted}
		}
		matrix.Fields[index] = row
	}
	return matrix
}

func matrixOf(ctx context.Context, kind string) (*Matrix, error) {
	g, err := openGrid(ctx, kind)
	if err != nil {
		return nil, err
	}
	return g.view(), nil
}

func (g *grid) role(id string) *MatrixRole {
	parsed, _ := clock.ParseID(id)
	index := slices.IndexFunc(g.roles, func(role MatrixRole) bool { return role.ID == parsed })
	if index < 0 {
		return nil
	}
	return &g.roles[index]
}

func (g *grid) wanted(entries []PermissionEntry) (cells, error) {
	var problems, refused fault.Problems
	desired, seen := cells{}, map[cell]bool{}
	for index, entry := range entries {
		path := fmt.Sprintf("entries.%d", index)
		known, _ := g.find(entry.FieldID)
		role, granted := g.role(entry.RoleID), fields.Access(entry.Access)
		before := len(problems)
		if known == nil {
			problems.Check(path+".field_id", "is not a field of this record type")
		}
		if role == nil {
			problems.Check(path+".role_id", "is not a role of the organization")
		}
		if granted != fields.Hidden && granted != fields.ReadOnly && granted != fields.Editable {
			problems.Check(path+".access", "must be one of hidden, read_only, editable")
		}
		if len(problems) > before {
			continue
		}
		at := cell{known.ID, role.ID}
		switch {
		case seen[at]:
			problems.Check(path, "is duplicated")
		case granted == fields.Editable:
		case !role.Configurable:
			problems.Check(path+".role_id", "the admin role always edits every field")
		case fields.LockedAccess(g.set.Entity, known):
			refused.Check(path+".access", fmt.Sprintf("the field %s cannot be restricted", known.Key))
		default:
			desired[at] = granted
		}
		seen[at] = true
	}
	if err := problems.Failure("invalid field permissions"); err != nil {
		return nil, err
	}
	if len(refused) > 0 {
		failure := fault.Fields("required and structural fields are always editable", refused...)
		failure.Code = "field_permission_locked"
		return nil, failure
	}
	return desired, nil
}

func (c cells) sorted(also cells) []cell {
	var every []cell
	for _, source := range []cells{c, also} {
		for at := range source {
			every = append(every, at)
		}
	}
	slices.SortFunc(every, func(left, right cell) int {
		return cmp.Or(cmp.Compare(left.field, right.field), cmp.Compare(left.role, right.role))
	})
	return slices.Compact(every)
}

func (g *grid) changes(desired cells) []change.Field {
	var changes []change.Field
	for _, at := range g.stored.sorted(desired) {
		before, after := cmp.Or(g.stored[at], fields.Editable), cmp.Or(desired[at], fields.Editable)
		if before == after {
			continue
		}
		name, holder := at.field, at.role
		if known, _ := g.find(at.field); known != nil {
			name = known.Key
		}
		if role := g.role(at.role); role != nil {
			holder = role.Key
		}
		changes = append(changes, change.Field{Field: name + "." + holder, Old: before, New: after})
	}
	return changes
}

func savePermissions(ctx context.Context, kind string, expected *time.Time, request PermissionsRequest) (*Matrix, error) {
	g, err := openGrid(ctx, kind)
	if err != nil {
		return nil, err
	}
	if g.version != nil {
		if err := crud.CheckVersion(expected, *g.version); err != nil {
			return nil, err
		}
	}
	desired, err := g.wanted(request.Entries)
	if err != nil {
		return nil, err
	}
	changes := g.changes(desired)
	if len(changes) == 0 {
		return g.view(), nil
	}
	now := clock.Now()
	err = g.commit(ctx, func(ctx context.Context, tx *database.Tx) error { return g.replace(ctx, tx, desired, now) }, change.Mutation{
		Type:    permissionsChanged,
		Payload: map[string]any{"record_type": g.set.Entity.Type, "restrictions": len(desired), "changed": len(changes)},
		Changes: changes,
	})
	if err != nil {
		return nil, err
	}
	g.stored, g.version = desired, &now
	return g.view(), nil
}

func (g *grid) replace(ctx context.Context, tx *database.Tx, desired cells, now time.Time) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	kind := g.set.Entity.Type
	if _, err := database.Exec(ctx, tx, "DELETE FROM field_permissions WHERE record_type = ?", kind); err != nil {
		return err
	}
	if len(desired) > 0 {
		s := database.NewStatement("INSERT INTO field_permissions (field_id, role_id, record_type, access, created_at, updated_at) VALUES ")
		for index, at := range desired.sorted(nil) {
			if index > 0 {
				s.Add(", ")
			}
			s.Add("(?, ?, ?, ?, ?, ?)", at.field, at.role, kind, string(desired[at]), now, now)
		}
		if _, err := database.Run(ctx, tx, s); err != nil {
			return err
		}
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO field_permission_versions (record_type, updated_at, updated_by) VALUES (?, ?, ?) AS new "+
		"ON DUPLICATE KEY UPDATE updated_at = new.updated_at, updated_by = new.updated_by", kind, now, scope.UserID)
	return err
}
