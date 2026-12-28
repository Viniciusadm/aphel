package tenancy

import (
	"context"
	"encoding/json"
	"log/slog"

	"aphel/clock"
	"aphel/database"
)

type Actor struct {
	OperatorID *string
	IP         *string
}

type Details map[string]any

func (c *Control) Audit(ctx context.Context, actor Actor, action string, one *Tenant, details Details) {
	var tenantID *string
	if one != nil {
		tenantID = &one.ID
	}
	written, err := database.JSON(details)
	if err == nil {
		_, err = database.Exec(ctx, c.DB,
			"INSERT INTO operator_audit (id, operator_id, action, tenant_id, details, ip) VALUES (?, ?, ?, ?, ?, ?)",
			clock.NewID(), actor.OperatorID, action, tenantID, written, actor.IP)
	}
	if err != nil {
		slog.ErrorContext(ctx, "could not record the operator action", "action", action, "error", err)
	}
}

type AuditEntry struct {
	ID         string          `json:"id"`
	Operator   *string         `json:"operator_email"`
	Action     string          `json:"action"`
	TenantID   *string         `json:"tenant_id"`
	Details    json.RawMessage `json:"details"`
	IP         *string         `json:"ip"`
	OccurredAt clock.Moment    `json:"occurred_at"`
}

func (c *Control) AuditPage(ctx context.Context, limit, offset int) ([]AuditEntry, int, error) {
	total, err := database.First(ctx, c.DB, database.Value[int], "SELECT COUNT(*) FROM operator_audit")
	if err != nil {
		return nil, 0, err
	}
	entries, err := database.All(ctx, c.DB, func(row database.Row) (entry AuditEntry, err error) {
		return entry, row.Scan(&entry.ID, &entry.Operator, &entry.Action, &entry.TenantID, &entry.Details, &entry.IP, &entry.OccurredAt)
	}, "SELECT a.id, o.email, a.action, a.tenant_id, a.details, a.ip, a.occurred_at"+
		" FROM operator_audit a LEFT JOIN operators o ON o.id = a.operator_id"+
		" ORDER BY a.occurred_at DESC, a.id DESC LIMIT ? OFFSET ?", limit, offset)
	return entries, *total, err
}
