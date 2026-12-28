package record

import (
	"context"

	"aphel/access"
	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

const recordAlias = "r"

type TeamReach func(s *database.Statement, kind, recordKey string, visible access.Visibility)

func (e *Entity) Restrict(s *database.Statement, scope *access.Scope, visible access.Visibility, alias string) {
	e.RestrictBy(s, scope, visible, alias, "id")
}

func (e *Entity) Live(s *database.Statement, scope *access.Scope, visible access.Visibility, alias string) {
	s.Add("TRUE")
	if e.DeletedColumn != "" {
		s.Add(" AND " + database.Column(alias, e.DeletedColumn) + " IS NULL")
	}
	e.Restrict(s, scope, visible, alias)
}

func (e *Entity) Parted(s *database.Statement, alias string) {
	if e.Partition != nil {
		s.Add(" AND "+database.Column(alias, e.Partition.Column)+" = ?", e.Partition.Value)
	}
}

func (e *Entity) RestrictBy(s *database.Statement, scope *access.Scope, visible access.Visibility, alias, key string) {
	e.Parted(s, alias)
	if visible.Reach == access.Organization || e.Has(Global) {
		return
	}
	s.Add(" AND (1 = 0")
	if e.TeamColumn != "" && len(visible.TeamIDs) > 0 {
		s.Add(" OR " + database.Column(alias, e.TeamColumn) + " IN ").AddList(visible.TeamIDs)
	}
	if e.OwnerColumn != "" {
		e.owned(s, visible, alias)
	}
	e.teams(s, visible, alias, database.Column(alias, key))
	e.shared(s, scope, visible, database.Column(alias, key))
	s.Add(")")
}

func (e *Entity) owned(s *database.Statement, visible access.Visibility, alias string) {
	owner := database.Column(alias, e.OwnerColumn)
	s.Add(" OR "+owner+" = ?", visible.UserID)
	if visible.Shares == access.SharedToRead && e.Members != nil {
		s.Add(" OR "+database.Column(alias, e.Members.RecordKey)+" IN (SELECT ma."+database.Quote(e.Members.RecordColumn)+
			" FROM "+database.Quote(e.Members.Table)+" ma WHERE ma."+database.Quote(e.Members.UserColumn)+" = ?)", visible.UserID)
	}
	if len(visible.TeamIDs) > 0 {
		s.Add(" OR " + owner + " IN (SELECT tm.user_id FROM team_memberships tm WHERE tm.team_id IN ").AddList(visible.TeamIDs).Add(")")
	}
}

func (e *Entity) teams(s *database.Statement, visible access.Visibility, alias, key string) {
	if visible.Reach != access.Team || !e.Has(TeamAccess) || e.TeamColumn != "" && visible.Shares == access.NotShared {
		return
	}
	for _, reach := range e.reaches {
		s.Add(" OR (")
		if e.TeamColumn != "" {
			s.Add(database.Column(alias, e.TeamColumn) + " IS NULL AND ")
		}
		reach(s, e.Type, key, visible)
		s.Add(")")
	}
}

func (e *Entity) shared(s *database.Statement, scope *access.Scope, visible access.Visibility, key string) {
	if visible.Shares == access.NotShared {
		return
	}
	s.Add(" OR "+key+" IN (SELECT rs.record_id FROM record_shares rs WHERE rs.record_type = ?", e.Type)
	s.Add(" AND ((rs.grantee_type = 'user' AND rs.grantee_id = ?)", visible.UserID)
	if len(scope.TeamIDs) > 0 {
		s.Add(" OR (rs.grantee_type = 'team' AND rs.grantee_id IN ").AddList(scope.TeamIDs).Add(")")
	}
	s.Add(")")
	if visible.Shares == access.SharedToEdit {
		s.Add(" AND rs.access = 'edit'")
	}
	s.Add(")")
}

func (e *Entity) Allows(ctx context.Context, permission access.Permission, id string) (bool, error) {
	found, err := e.Among(ctx, permission, []string{id})
	if fault.Forbids(err) {
		return false, nil
	}
	return len(found) > 0, err
}

func (e *Entity) Among(ctx context.Context, permission access.Permission, ids []string) ([]string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := scope.Visible(permission)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT r.id FROM " + database.Quote(e.Table) + " r WHERE r.id IN ").AddList(ids)
	e.Restrict(statement, scope, visible, recordAlias)
	return database.Select(ctx, db, database.Value[string], statement)
}
