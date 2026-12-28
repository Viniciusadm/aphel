package customer_portal

import (
	"context"
	"time"

	"aphel/change"
	"aphel/contracts/people"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

const accessTable = "customer_portal_access"

type grant struct {
	ID        string     `db:"id,key"`
	PersonID  string     `db:"person_id,fixed"`
	CompanyID string     `db:"company_id,fixed"`
	Role      string     `db:"role"`
	InvitedAt *time.Time `db:"invited_at"`
	CreatedBy *string    `db:"created_by,fixed"`
	CreatedAt time.Time  `db:"created_at"`
	UpdatedAt time.Time  `db:"updated_at"`
}

var grants = table.New[grant](accessTable)

func findGrant(ctx context.Context, id string) (*grant, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return grants.Find(ctx, db, id)
}

func findPair(ctx context.Context, person, company string) (*grant, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return grants.First(ctx, db, "WHERE person_id = ? AND company_id = ?", person, company)
}

func grantsOfCompany(ctx context.Context, company string) ([]grant, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return grants.Select(ctx, db, "WHERE company_id = ? ORDER BY created_at LIMIT 200", company)
}

func grantsOfPerson(ctx context.Context, person string) ([]grant, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return grants.Select(ctx, db, "WHERE person_id = ? ORDER BY created_at LIMIT 200", person)
}

func peopleReaching(ctx context.Context, companies []string) ([]string, error) {
	if len(companies) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string],
		"SELECT DISTINCT person_id FROM "+accessTable+" WHERE company_id IN ("+database.Marks(len(companies))+") LIMIT 500", database.Arguments(companies)...)
}

func peopleWithAccess(ctx context.Context, company string, among []string) ([]string, error) {
	if len(among) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string],
		"SELECT person_id FROM "+accessTable+" WHERE company_id = ? AND person_id IN ("+database.Marks(len(among))+")",
		append([]any{company}, database.Arguments(among)...)...)
}

func markInvited(ctx context.Context, id string, now time.Time) error {
	db, err := tenant.DB(ctx)
	if err == nil {
		_, err = database.Exec(ctx, db, "UPDATE "+accessTable+" SET invited_at = ? WHERE id = ?", now, id)
	}
	return err
}

func forget(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	column := "company_id"
	if subject.Type == people.Record {
		column = "person_id"
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM "+accessTable+" WHERE "+column+" = ?", subject.ID)
	return err
}

func purge(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM "+accessTable)
	return err
}

func countAll(ctx context.Context) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.First(ctx, db, database.Value[int64], "SELECT COUNT(*) FROM "+accessTable)
	if err != nil {
		return 0, err
	}
	return *total, nil
}
