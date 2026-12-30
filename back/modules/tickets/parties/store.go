package parties

import (
	"context"

	"aphel/database"
	"aphel/tenant"
)

func lastCompany(ctx context.Context, conversation string) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := database.First(ctx, db, database.Value[string], `SELECT t.organization_id FROM ticket_inbound i JOIN tickets t ON t.id = i.ticket_id
		WHERE i.conversation_id = ? AND t.deleted_at IS NULL AND t.organization_id IS NOT NULL ORDER BY t.created_at DESC LIMIT 1`, conversation)
	if err != nil || found == nil {
		return "", err
	}
	return *found, nil
}
