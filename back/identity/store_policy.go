package identity

import (
	"context"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
)

func findPolicy(ctx context.Context) (*policyAnswer, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	const missing = "(SELECT COUNT(*) FROM users u JOIN roles r ON r.id = u.role_id LEFT JOIN user_two_factor t ON t.user_id = u.id AND t.enabled_at IS NOT NULL " +
		"WHERE u.status = 'active' AND t.user_id IS NULL AND (o.two_factor_policy = 'everyone' OR o.two_factor_policy = 'admins' AND r.`key` = 'admin'))"
	found, err := database.First(ctx, db, func(row database.Row) (found policyAnswer, err error) {
		return found, row.Scan(&found.Policy, &found.Missing)
	}, "SELECT o.two_factor_policy, "+missing+" FROM organization_settings o WHERE o.id = 1")
	if err == nil && found == nil {
		found = &policyAnswer{Policy: policyNone}
	}
	return found, err
}

func writePolicy(ctx context.Context, tx *database.Tx, policy string) error {
	_, err := database.Exec(ctx, tx, "UPDATE organization_settings SET two_factor_policy = ?, updated_at = ? WHERE id = 1", policy, clock.Now())
	return err
}
