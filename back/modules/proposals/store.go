package proposals

import (
	"context"

	"aphel/access"
	"aphel/database"
	"aphel/fault"
	"aphel/table"
	"aphel/tenant"
)

var (
	templates = table.New[template]("proposals_templates")
	proposals = table.New[document]("proposals_documents")
)

type person struct{ name, email string }

func (p *person) called() string {
	if p == nil {
		return ""
	}
	return p.name
}

func (p *person) address() string {
	if p == nil {
		return ""
	}
	return p.email
}

func identity(ctx context.Context, scope *access.Scope) (*person, error) {
	if scope.IsSystem() {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found person, err error) {
		return found, row.Scan(&found.name, &found.email)
	}, "SELECT display_name, email FROM users WHERE id = ?", scope.UserID)
}

func listTemplates(ctx context.Context, all bool) ([]template, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return templates.Select(ctx, db, "WHERE (? OR is_active = 1) ORDER BY is_default DESC, name, id", all)
}

func templateBy(ctx context.Context, column, value string) (*template, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return templates.First(ctx, db, "WHERE "+database.Quote(column)+" = ?", value)
}

func defaultTemplate(ctx context.Context) (*template, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return templates.First(ctx, db, "WHERE is_active = 1 ORDER BY is_default DESC, created_at, id LIMIT 1")
}

func anyTemplate(ctx context.Context) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[string], "SELECT id FROM proposals_templates LIMIT 1")
	return found != nil, err
}

func keysLike(ctx context.Context, base string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string],
		"SELECT template_key FROM proposals_templates WHERE template_key = ? OR LEFT(template_key, ?) = ?", base, len(base)+1, base+"_")
}

func addTemplate(ctx context.Context, tx *database.Tx, made *template) error {
	err := templates.Insert(ctx, tx, made)
	if database.Duplicated(err) {
		return fault.New(fault.Conflict, codeKeyTaken, "a template with this key already exists")
	}
	if err != nil {
		return err
	}
	return made.standAlone(ctx, tx)
}

func saveTemplate(ctx context.Context, tx *database.Tx, changed *template) error {
	if err := templates.Update(ctx, tx, changed); err != nil {
		return err
	}
	return changed.standAlone(ctx, tx)
}

func (t *template) standAlone(ctx context.Context, tx *database.Tx) error {
	if !t.Default {
		return nil
	}
	_, err := database.Exec(ctx, tx, "UPDATE proposals_templates SET is_default = 0 WHERE id <> ? AND is_default = 1", t.ID)
	return err
}

func nextNumber(ctx context.Context, tx *database.Tx) (uint32, error) {
	_, err := database.Exec(ctx, tx, "INSERT INTO proposals_counters (id, last_number) VALUES (1, 1) ON DUPLICATE KEY UPDATE last_number = last_number + 1")
	if err != nil {
		return 0, err
	}
	number, err := database.First(ctx, tx, database.Value[uint32], "SELECT last_number FROM proposals_counters WHERE id = 1")
	if err != nil || number == nil {
		return 0, err
	}
	return *number, nil
}

func documentsOf(ctx context.Context, deal string) ([]document, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return proposals.Select(ctx, db, "WHERE deal_id = ? ORDER BY created_at DESC, number DESC LIMIT 200", deal)
}
