package deals

import (
	"context"

	"aphel/database"
	"aphel/tenant"
)

const memberQuery = "SELECT m.id, m.deal_id, m.user_id, u.display_name, u.status = 'active', r.id, r.`key`, r.name, m.credit_percent, m.added_by, m.created_at, m.updated_at " +
	"FROM deal_members m JOIN users u ON u.id = m.user_id LEFT JOIN deal_member_roles r ON r.id = m.role_id WHERE m.deal_id = ? ORDER BY m.created_at, m.id"

func scanMember(row database.Row) (found member, err error) {
	var role, key, name *string
	err = row.Scan(&found.ID, &found.DealID, &found.User.ID, &found.User.Name, &found.Active, &role, &key, &name, &found.Credit.Decimal, &found.AddedBy, &found.CreatedAt, &found.UpdatedAt)
	if role != nil {
		found.Role = &roleRef{*role, *key, *name}
	}
	return found, err
}

func membersOf(ctx context.Context, deal string) ([]member, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return listMembers(ctx, db, deal)
}

func listMembers(ctx context.Context, q database.Querier, deal string) ([]member, error) {
	found, err := database.All(ctx, q, scanMember, memberQuery, deal)
	return append([]member{}, found...), err
}

func lockTeam(ctx context.Context, tx *database.Tx, deal string) ([]member, error) {
	found, err := database.First(ctx, tx, database.Value[string], "SELECT id FROM deals WHERE id = ? AND deleted_at IS NULL FOR UPDATE", deal)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, missing()
	}
	return listMembers(ctx, tx, deal)
}

func (m *member) roleID() *string {
	if m.Role == nil {
		return nil
	}
	return &m.Role.ID
}

func insertMember(ctx context.Context, tx *database.Tx, added *member) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO deal_members (id, deal_id, user_id, role_id, credit_percent, added_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		added.ID, added.DealID, added.User.ID, added.roleID(), added.Credit.Decimal, added.AddedBy, added.CreatedAt, added.UpdatedAt)
	return err
}

func saveMember(ctx context.Context, tx *database.Tx, saved *member) error {
	_, err := database.Exec(ctx, tx, "UPDATE deal_members SET role_id = ?, credit_percent = ?, updated_at = ? WHERE id = ?", saved.roleID(), saved.Credit.Decimal, saved.UpdatedAt, saved.ID)
	return err
}

func deleteMember(ctx context.Context, tx *database.Tx, removed *member) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM deal_members WHERE deal_id = ? AND id = ?", removed.DealID, removed.ID)
	return err
}
