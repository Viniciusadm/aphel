package record

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

const recordAlias = "r"

func (e *Entity) restrict(s *database.Statement, scope *access.Scope, visible access.Visibility, alias string) {
	if e.Partition != nil {
		s.Add(" AND "+database.Column(alias, e.Partition.Column)+" = ?", e.Partition.Value)
	}
	if visible.Reach == access.Organization || e.Has(globalTrait) {
		return
	}
	s.Add(" AND (1 = 0")
	if e.TeamColumn != "" && len(visible.TeamIDs) > 0 {
		s.Add(" OR " + database.Column(alias, e.TeamColumn) + " IN ").AddList(visible.TeamIDs)
	}
	if e.OwnerColumn != "" {
		e.owned(s, visible, alias)
	}
	e.shared(s, scope, visible, alias)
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

func (e *Entity) shared(s *database.Statement, scope *access.Scope, visible access.Visibility, alias string) {
	if visible.Shares == access.NotShared {
		return
	}
	s.Add(" OR "+alias+".id IN (SELECT rs.record_id FROM record_shares rs WHERE rs.record_type = ?", e.Type)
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
	e.restrict(statement, scope, visible, recordAlias)
	return database.Select(ctx, db, database.Value[string], statement)
}

func (e *Entity) Ref(id string) change.Ref { return change.Ref{Type: e.Type, ID: id} }
