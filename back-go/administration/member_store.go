package administration

import (
	"context"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/identity"
	"aphel/tenant"
)

const touchUser = "UPDATE users SET updated_at = UTC_TIMESTAMP(6) WHERE id = ?"

type step func(ctx context.Context, tx *database.Tx) error

func (m *Member) act(ctx context.Context, verb string, payload any, changes []change.Field, write step) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := write(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record:  &change.Ref{Type: "member", ID: m.ID},
			Type:    "member." + verb,
			Payload: payload,
			Changes: changes,
		})
	})
}

func run(ctx context.Context, tx *database.Tx, id string, statements ...string) error {
	for _, text := range statements {
		if _, err := database.Exec(ctx, tx, text, id); err != nil {
			return err
		}
	}
	return nil
}

func (m *Member) lock(ctx context.Context, tx *database.Tx) (string, error) {
	status, err := database.First(ctx, tx, database.Value[string], "SELECT status FROM users WHERE id = ? FOR UPDATE", m.ID)
	if err != nil {
		return "", err
	}
	if status == nil {
		return "", memberNotFound("")
	}
	return *status, nil
}

func (m *Member) lockInvited(ctx context.Context, tx *database.Tx) error {
	status, err := m.lock(ctx, tx)
	if err == nil && status != invited {
		err = notInvited()
	}
	return err
}

func (m *Member) keepAnAdmin(ctx context.Context, tx *database.Tx) error {
	admins, err := database.All(ctx, tx, database.Value[string],
		"SELECT u.id FROM users u JOIN roles r ON r.id = u.role_id WHERE u.status = 'active' AND r.is_system = TRUE AND r.`key` = 'admin' ORDER BY u.id FOR UPDATE")
	if err == nil && len(admins) == 1 && admins[0] == m.ID {
		return fault.New(fault.Conflict, "last_admin", "the organization needs at least one active administrator")
	}
	return err
}

func (m *Member) insert(ctx context.Context, tx *database.Tx, inviter string) error {
	inserted, err := database.Exec(ctx, tx, "INSERT INTO users (id, email, password_hash, display_name, status, role_id, invited_by, email_verified_at) "+
		"SELECT ?, ?, NULL, ?, 'invited', r.id, ?, CURRENT_TIMESTAMP(6) FROM roles r WHERE r.id = ?", m.ID, m.Email, m.Name, inviter, m.Role.ID)
	switch {
	case database.Duplicated(err):
		return alreadyMember()
	case err == nil && inserted != 1:
		return fault.New(fault.NotFound, "", "role was not found")
	}
	return err
}

func (m *Member) saveRole(ctx context.Context, tx *database.Tx, role RoleSummary) error {
	if !role.admin() {
		if err := m.keepAnAdmin(ctx, tx); err != nil {
			return err
		}
	}
	if _, err := m.lock(ctx, tx); err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "UPDATE users SET role_id = ?, updated_at = UTC_TIMESTAMP(6) WHERE id = ?", role.ID, m.ID); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM user_additional_roles WHERE user_id = ? AND role_id = ?", m.ID, role.ID)
	return err
}

func (m *Member) saveAdditional(ctx context.Context, tx *database.Tx, ids []string) error {
	if _, err := m.lock(ctx, tx); err != nil {
		return err
	}
	if err := run(ctx, tx, m.ID, "DELETE FROM user_additional_roles WHERE user_id = ?", touchUser); err != nil || len(ids) == 0 {
		return err
	}
	_, err := database.Run(ctx, tx, database.NewStatement("INSERT INTO user_additional_roles (user_id, role_id) SELECT u.id, r.id FROM users u JOIN roles r ON r.id <> u.role_id WHERE u.id = ? AND r.id IN ", m.ID).AddList(ids))
	return err
}

func (m *Member) saveTeams(ctx context.Context, tx *database.Tx, ids []string) error {
	if _, err := m.lock(ctx, tx); err != nil {
		return err
	}
	left := database.NewStatement("UPDATE teams t JOIN team_memberships tm ON tm.team_id = t.id SET t.updated_at = UTC_TIMESTAMP(6) WHERE tm.user_id = ?", m.ID)
	removed := database.NewStatement("DELETE FROM team_memberships WHERE user_id = ?", m.ID)
	statements := []*database.Statement{left, removed}
	if len(ids) > 0 {
		left.Add(" AND tm.team_id NOT IN ").AddList(ids)
		removed.Add(" AND team_id NOT IN ").AddList(ids)
		statements = append(statements,
			database.NewStatement("UPDATE teams SET updated_at = UTC_TIMESTAMP(6) WHERE id IN ").AddList(ids).
				Add(" AND id NOT IN (SELECT tm.team_id FROM team_memberships tm WHERE tm.user_id = ?)", m.ID),
			database.NewStatement("INSERT IGNORE INTO team_memberships (team_id, user_id, is_manager) SELECT t.id, ?, FALSE FROM teams t WHERE t.id IN ", m.ID).AddList(ids))
	}
	for _, statement := range statements {
		if _, err := database.Run(ctx, tx, statement); err != nil {
			return err
		}
	}
	return run(ctx, tx, m.ID, touchUser)
}

func (m *Member) saveEmail(ctx context.Context, tx *database.Tx, email string, verified bool) error {
	if _, err := m.lock(ctx, tx); err != nil {
		return err
	}
	now := clock.Now()
	_, err := database.Exec(ctx, tx, "UPDATE users SET email = ?, email_verified_at = CASE WHEN status = 'invited' OR ? THEN ? ELSE NULL END, updated_at = UTC_TIMESTAMP(6) WHERE id = ?",
		email, verified, now, m.ID)
	if database.Duplicated(err) {
		return emailTaken()
	}
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "UPDATE user_tokens SET used_at = ? WHERE user_id = ? AND used_at IS NULL", now, m.ID)
	return err
}

func (m *Member) deactivate(ctx context.Context, tx *database.Tx) error {
	if err := run(ctx, tx, m.ID, "UPDATE users SET status = 'deactivated', updated_at = UTC_TIMESTAMP(6) WHERE id = ?"); err != nil {
		return err
	}
	_, err := identity.Revocation{UserID: m.ID}.Apply(ctx, tx)
	return err
}

func (m *Member) suspend(ctx context.Context, tx *database.Tx) error {
	if err := m.keepAnAdmin(ctx, tx); err != nil {
		return err
	}
	if _, err := m.lock(ctx, tx); err != nil {
		return err
	}
	return m.deactivate(ctx, tx)
}

func (m *Member) reactivate(ctx context.Context, tx *database.Tx) error {
	return run(ctx, tx, m.ID, "UPDATE users SET status = 'active', updated_at = UTC_TIMESTAMP(6) WHERE id = ? AND status = 'deactivated'")
}

func (m *Member) remove(ctx context.Context, tx *database.Tx) error {
	if err := m.keepAnAdmin(ctx, tx); err != nil {
		return err
	}
	status, err := m.lock(ctx, tx)
	if err != nil {
		return err
	}
	if err := identity.CancelInvitation(ctx, tx, m.ID); err != nil {
		return err
	}
	if status == invited {
		return run(ctx, tx, m.ID, "DELETE FROM users WHERE id = ?")
	}
	if err := run(ctx, tx, m.ID, "DELETE FROM team_memberships WHERE user_id = ?"); err != nil {
		return err
	}
	return m.deactivate(ctx, tx)
}

func (m *Member) cancel(ctx context.Context, tx *database.Tx) error {
	if err := m.lockInvited(ctx, tx); err != nil {
		return err
	}
	if err := identity.CancelInvitation(ctx, tx, m.ID); err != nil {
		return err
	}
	return run(ctx, tx, m.ID, "DELETE FROM users WHERE id = ? AND status = 'invited'")
}
