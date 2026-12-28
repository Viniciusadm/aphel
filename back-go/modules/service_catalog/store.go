package service_catalog

import (
	"context"
	"strings"
	"time"

	"aphel/contracts/services"
	"aphel/database"
	"aphel/tenant"
)

const selection = `SELECT id, name, description, team_id, default_priority, execution_mode, required_info, task_templates, ai_instructions,
	customer_requestable, audience, archived_at IS NOT NULL FROM service_catalog_services `

func linesOf(written ...string) []string {
	lines := []string{}
	for _, text := range written {
		for line := range strings.Lines(text) {
			if line = strings.TrimSpace(line); line != "" {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

func joined(lines []string) *string {
	if len(lines) == 0 {
		return nil
	}
	text := strings.Join(lines, "\n")
	return &text
}

func scan(row database.Row) (found services.Service, err error) {
	var required, tasks *string
	err = row.Scan(&found.ID, &found.Name, &found.Description, &found.TeamID, &found.Priority, &found.Execution, &required, &tasks,
		&found.Instructions, &found.Requestable, &found.Audience, &found.Archived)
	found.Required, found.Tasks = linesOf(textOf(required)), linesOf(textOf(tasks))
	return found, err
}

func textOf(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

type catalog struct{}

func (catalog) Find(ctx context.Context, id string) (*services.Service, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scan, selection+"WHERE id = ?", id)
}

func (catalog) Active(ctx context.Context) ([]services.Service, error) {
	return listed(ctx, "WHERE archived_at IS NULL ORDER BY name, id")
}

func listed(ctx context.Context, rest string) ([]services.Service, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, scan, selection+rest)
}

func save(ctx context.Context, tx *database.Tx, service *services.Service, isNew bool, at time.Time) error {
	written := []any{
		service.Name, service.Description, service.TeamID, service.Priority, service.Execution, joined(service.Required), joined(service.Tasks),
		service.Instructions, service.Requestable, service.Audience, at,
	}
	statement := `UPDATE service_catalog_services SET name = ?, description = ?, team_id = ?, default_priority = ?, execution_mode = ?, required_info = ?,
		task_templates = ?, ai_instructions = ?, customer_requestable = ?, audience = ?, archived_at = NULL, updated_at = ? WHERE id = ?`
	if isNew {
		statement = `INSERT INTO service_catalog_services (name, description, team_id, default_priority, execution_mode, required_info,
			task_templates, ai_instructions, customer_requestable, audience, updated_at, id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	}
	written = append(written, service.ID)
	if isNew {
		written = append(written, at)
	}
	_, err := database.Exec(ctx, tx, statement, written...)
	return err
}
