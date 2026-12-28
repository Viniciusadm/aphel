package people

import (
	"context"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/people"
	"aphel/database"
	"aphel/httpapi"
	"aphel/record"
	"aphel/tenant"
)

type link struct {
	ID        *string
	CompanyID string
	Role      *role
	Primary   bool
	CreatedAt *clock.Moment
}

func scanLink(row database.Row) (found link, err error) {
	return found, row.Scan(&found.ID, &found.CompanyID, &found.Role, &found.Primary, &found.CreatedAt)
}

func linksOf(ctx context.Context, person string) ([]link, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, scanLink, "SELECT NULL, c.company_id, NULL, TRUE, NULL FROM people c WHERE c.deleted_at IS NULL AND c.company_id IS NOT NULL AND c.id = ? "+
		"UNION ALL SELECT l.id, l.company_id, l.role, FALSE, l.created_at FROM people_organizations l WHERE l.contact_id = ?", person, person)
}

func findLink(ctx context.Context, person, company string) (*link, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scanLink, "SELECT id, company_id, role, FALSE, created_at FROM people_organizations WHERE contact_id = ? AND company_id = ?", person, company)
}

func insertLink(ctx context.Context, tx *database.Tx, person, company string, chosen *role) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO people_organizations (id, contact_id, company_id, role, created_at) VALUES (?, ?, ?, ?, ?)",
		clock.NewID(), person, company, chosen, clock.Now())
	return err
}

func deleteLink(ctx context.Context, tx *database.Tx, person, company string) (bool, error) {
	removed, err := database.Exec(ctx, tx, "DELETE FROM people_organizations WHERE contact_id = ? AND company_id = ?", person, company)
	return removed > 0, err
}

func unlinkCompany(ctx context.Context, tx *database.Tx, company string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM people_organizations WHERE company_id = ?", company)
	return err
}

func companiesLinked(ctx context.Context, persons []string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string],
		database.NewStatement("SELECT company_id FROM people WHERE company_id IS NOT NULL AND id IN ").AddList(persons).
			Add(" UNION SELECT company_id FROM people_organizations WHERE contact_id IN ").AddList(persons))
}

type companyPerson struct {
	link     link
	id, name string
	email    *string
	phone    *string
	mobile   *string
	jobTitle *string
}

func peopleOf(ctx context.Context, owner *record.Entity, scope *access.Scope, company string, page httpapi.Page) ([]companyPerson, int, error) {
	visible, err := scope.Visible(owner.Read)
	if err != nil {
		return nil, 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	source := func(s *database.Statement) *database.Statement {
		s.Add(" FROM people r LEFT JOIN people_organizations l ON l.contact_id = r.id AND l.company_id = ? WHERE (r.company_id = ? OR l.id IS NOT NULL) AND ", company, company)
		owner.Live(s, scope, visible, "r")
		return s
	}
	total, err := database.Select(ctx, db, database.Value[int], source(database.NewStatement("SELECT COUNT(*)")))
	if err != nil {
		return nil, 0, err
	}
	found, err := database.Select(ctx, db, func(row database.Row) (one companyPerson, err error) {
		return one, row.Scan(&one.id, &one.name, &one.email, &one.phone, &one.mobile, &one.jobTitle, &one.link.ID, &one.link.Role, &one.link.Primary)
	}, source(database.NewStatement("SELECT r.id, r.full_name, r.email, r.phone, r.mobile, r.job_title, l.id, l.role, r.company_id <=> ? AS is_primary", company)).
		Add(" ORDER BY is_primary DESC, r.full_name, r.id LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, total[0], err
}

func scanPrimary(row database.Row) (found people.PrimaryOrganization, err error) {
	return found, row.Scan(&found.PersonID, &found.OrganizationID)
}

func primaryOf(ctx context.Context, persons []string, withDeleted bool) ([]people.PrimaryOrganization, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := database.NewStatement("SELECT id, company_id FROM people WHERE company_id IS NOT NULL AND id IN ").AddList(persons)
	if !withDeleted {
		s.Add(" AND deleted_at IS NULL")
	}
	return database.Select(ctx, db, scanPrimary, s)
}

func primaryPage(ctx context.Context, companies []string, after string) ([]people.PrimaryOrganization, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := database.NewStatement("SELECT id, company_id FROM people WHERE deleted_at IS NULL AND company_id IN ").AddList(companies)
	if after != "" {
		s.Add(" AND id > ?", after)
	}
	return database.Select(ctx, db, scanPrimary, s.Add(" ORDER BY id LIMIT ?", mostTargets))
}

type movement struct {
	counted   string
	statement string
	arguments []any
}

func movements(recordType, from, to string) []movement {
	switch recordType {
	case kind:
		return []movement{
			{"organizations", "UPDATE IGNORE people_organizations SET contact_id = ? WHERE contact_id = ?", []any{to, from}},
			{"", "DELETE FROM people_organizations WHERE contact_id = ?", []any{from}},
			{"", "DELETE l FROM people_organizations l JOIN people c ON c.id = l.contact_id WHERE l.contact_id = ? AND l.company_id = c.company_id", []any{to}},
		}
	case companyKind:
		return []movement{
			{"people", "UPDATE people SET company_id = ? WHERE company_id = ?", []any{to, from}},
			{"people", "UPDATE IGNORE people_organizations SET company_id = ? WHERE company_id = ?", []any{to, from}},
			{"", "DELETE FROM people_organizations WHERE company_id = ?", []any{from}},
			{"", "DELETE l FROM people_organizations l JOIN people c ON c.id = l.contact_id WHERE l.company_id = ? AND c.company_id = l.company_id", []any{to}},
		}
	}
	return nil
}

func moveReferences(ctx context.Context, tx *database.Tx, recordType, from, to string) (map[string]int64, error) {
	moved := map[string]int64{}
	for _, step := range movements(recordType, from, to) {
		changed, err := database.Exec(ctx, tx, step.statement, step.arguments...)
		if err != nil {
			return nil, err
		}
		if step.counted != "" {
			moved[step.counted] += changed
		}
	}
	return moved, nil
}
