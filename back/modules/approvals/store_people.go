package approvals

import (
	"context"

	"aphel/access"
	"aphel/contracts/formulas"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const managing = "EXISTS (SELECT 1 FROM team_memberships manager WHERE manager.user_id = m.id AND manager.is_manager = TRUE AND manager.team_id IN "

func users(ctx context.Context, q database.Querier, condition string, value string) ([]string, error) {
	return database.All(ctx, q, database.Value[string], "SELECT DISTINCT m.id FROM users m WHERE m.status = 'active' AND "+condition+" ORDER BY m.id", value)
}

func activeUser(ctx context.Context, id string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := users(ctx, db, "m.id = ?", id)
	return len(found) > 0, err
}

func roleExists(ctx context.Context, id string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM roles WHERE id = ?", id)
}

func managers(ctx context.Context, tx *database.Tx) ([]string, error) {
	return users(ctx, tx, "EXISTS (SELECT 1 FROM role_permissions rp WHERE (rp.role_id = m.role_id "+
		"OR rp.role_id IN (SELECT ar.role_id FROM user_additional_roles ar WHERE ar.user_id = m.id)) AND rp.permission = ?)", string(manage))
}

func (s *snapshot) approvers(ctx context.Context, tx *database.Tx, owner *string) ([]string, error) {
	switch s.Kind {
	case oneUser:
		if s.UserID != nil {
			return users(ctx, tx, "m.id = ?", *s.UserID)
		}
	case aRole:
		if s.RoleID != nil {
			return users(ctx, tx, "EXISTS (SELECT 1 FROM (SELECT ? AS role_id) wanted WHERE wanted.role_id = m.role_id "+
				"OR wanted.role_id IN (SELECT ar.role_id FROM user_additional_roles ar WHERE ar.user_id = m.id))", *s.RoleID)
		}
	case ownerManager:
		if owner != nil {
			return teamManagers(ctx, tx, *owner)
		}
	}
	return nil, nil
}

func teamManagers(ctx context.Context, tx *database.Tx, owner string) ([]string, error) {
	for _, teams := range []string{
		"(SELECT tm.team_id FROM team_memberships tm JOIN teams t ON t.id = tm.team_id WHERE tm.user_id = ?))",
		"(SELECT t.parent_team_id FROM team_memberships tm JOIN teams t ON t.id = tm.team_id WHERE tm.user_id = ? AND t.parent_team_id IS NOT NULL))",
	} {
		found, err := users(ctx, tx, managing+teams, owner)
		if err != nil {
			return nil, err
		}
		var others []string
		for _, id := range found {
			if id != owner {
				others = append(others, id)
			}
		}
		if len(others) > 0 {
			return others, nil
		}
	}
	return nil, nil
}

func userNames(ctx context.Context, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Pairs(ctx, db, "SELECT id, display_name FROM users WHERE id IN ("+database.Marks(len(ids))+")", database.Arguments(ids)...)
}

func roleKeys(ctx context.Context) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Pairs(ctx, db, "SELECT id, `key` FROM roles")
}

func memberEmails(ctx context.Context) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Pairs(ctx, db, "SELECT id, email FROM users WHERE status = 'active'")
}

func ownerOf(ctx context.Context, q database.Querier, entity *record.Entity, id string, visible *access.Visibility) (owner *string, found bool, err error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, false, err
	}
	column := "NULL"
	if entity.OwnerColumn != "" {
		column = database.Column("r", entity.OwnerColumn)
	}
	s := database.NewStatement("SELECT "+column+" FROM "+database.Quote(entity.Table)+" r WHERE r.id = ?", id)
	if visible != nil {
		entity.Live(s.Add(" AND "), scope, *visible, "r")
	} else {
		if entity.DeletedColumn != "" {
			s.Add(" AND " + database.Column("r", entity.DeletedColumn) + " IS NULL")
		}
		entity.Parted(s, "r")
	}
	known, err := database.SelectFirst(ctx, q, database.Value[*string], s)
	if err != nil || known == nil {
		return nil, false, err
	}
	return *known, true, nil
}

func reachable(ctx context.Context, entity *record.Entity, id string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return records.Reachable(ctx, db, entity, entity.Read, id, "")
}

func (p *policy) predicate() *field.Definition {
	const key = "approval_condition"
	return &field.Definition{RecordType: p.RecordType, Key: key, Label: key, Type: field.Checkbox, Active: true, Config: field.Config{Expression: *p.Formula, Result: field.Checkbox}}
}

func (p *policy) conditionProblems(ctx context.Context, entity *record.Entity) (fault.Problems, error) {
	ctx, err := elevated(ctx)
	if err != nil {
		return nil, err
	}
	switch p.ConditionKind {
	case byFilter:
		return query.Check(ctx, entity, p.Filter, nil)
	case byFormula:
		predicates, err := formulas.PredicatesOf(ctx)
		if err != nil {
			return nil, err
		}
		messages, err := predicates.Violations(ctx, p.predicate())
		var problems fault.Problems
		for _, message := range messages {
			problems.Check("formula", message)
		}
		return problems, err
	}
	return nil, nil
}

func (p *policy) matches(ctx context.Context, tx *database.Tx, entity *record.Entity, id string) (bool, error) {
	if p.ConditionKind == always {
		return true, nil
	}
	ctx, err := elevated(ctx)
	if err != nil {
		return false, err
	}
	if p.ConditionKind == byFormula {
		predicates, err := formulas.PredicatesOf(ctx)
		if err != nil {
			return false, err
		}
		return predicates.Matches(ctx, p.predicate(), id)
	}
	plan, err := query.Prepare(ctx, entity, &query.Query{Filter: query.And(*p.Filter, *query.Where("id", query.Eq, id)), Archived: query.WithArchived, Limit: 1})
	if err != nil {
		if fault.From(err).Kind == fault.Validation {
			return false, nil
		}
		return false, err
	}
	found, err := database.SelectFirst(ctx, tx, database.Value[string], plan.IDs())
	return found != nil, err
}

func lockableFields(ctx context.Context, entity *record.Entity) ([]string, error) {
	set, err := fields.All(ctx, entity)
	if err != nil {
		return nil, err
	}
	keys := []string{fields.CustomPrefix}
	for index := range set.Fields {
		if known := &set.Fields[index]; known.Custom() {
			keys = append(keys, fields.CustomPath(known.Definition.Key))
		} else {
			keys = append(keys, known.Definition.Key)
		}
	}
	return keys, nil
}
