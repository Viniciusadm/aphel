package forms

import (
	"context"
	"regexp"

	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
)

const countedQuery = `, COALESCE(s.accepted, 0), COALESCE(s.spam, 0), COALESCE(s.failed, 0), s.last_at FROM forms_forms LEFT JOIN (
	SELECT form_id, SUM(status = 'accepted') AS accepted, SUM(status = 'spam') AS spam, SUM(status = 'failed') AS failed,
		MAX(CASE WHEN status = 'accepted' THEN created_at END) AS last_at
	FROM forms_submissions`

var publicIDShape = regexp.MustCompile(`^[A-Za-z0-9_]{0,64}$`)

func scanCounted(row database.Row) (found countedForm, err error) {
	return found, row.Scan(append(formRows.Targets(&found.form), &found.accepted, &found.spam, &found.failed, &found.last)...)
}

func allForms(ctx context.Context) ([]countedForm, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, scanCounted, "SELECT "+formRows.Columns()+countedQuery+
		" GROUP BY form_id) s ON s.form_id = forms_forms.id ORDER BY forms_forms.created_at DESC, forms_forms.id DESC")
}

func countForms(ctx context.Context) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM "+formsTable)
	if err != nil {
		return 0, err
	}
	return *total, nil
}

func findForm(ctx context.Context, written string) (*countedForm, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, notFound()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, scanCounted, "SELECT "+formRows.Columns()+countedQuery+
		" WHERE form_id = ? GROUP BY form_id) s ON s.form_id = forms_forms.id WHERE forms_forms.id = ?", id, id)
	if err == nil && found == nil {
		err = notFound()
	}
	return found, err
}

func plainForm(ctx context.Context, id string) (*form, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return formRows.Find(ctx, db, id)
}

func activeForms(ctx context.Context) ([]form, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return formRows.Select(ctx, db, "WHERE is_active ORDER BY created_at DESC, id DESC")
}

func publishedForm(ctx context.Context, publicID string) (*form, error) {
	if !publicIDShape.MatchString(publicID) {
		return nil, notFound()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := formRows.First(ctx, db, "WHERE public_id = ?", publicID)
	if err == nil && (found == nil || !found.Active) {
		return nil, notFound()
	}
	return found, err
}

func removeForm(ctx context.Context, tx *database.Tx, known *form) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM "+submissionsTable+" WHERE form_id = ?", known.ID); err != nil {
		return err
	}
	return formRows.Delete(ctx, tx, known)
}

func keepSubmission(ctx context.Context, row *submission) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return submissionRows.Insert(ctx, db, row)
}

func submissionsOf(ctx context.Context, formID string, wanted status, limit, offset int) (found []submission, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	where := database.NewStatement("WHERE form_id = ?", formID)
	if wanted != "" {
		where.Add(" AND status = ?", wanted)
	}
	counted, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM "+submissionsTable+" ").Append(where))
	if err != nil || *counted == 0 {
		return nil, 0, err
	}
	found, err = submissionRows.Where(ctx, db, where.Add(" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", limit, offset))
	return found, *counted, err
}

type person struct {
	ID    string `json:"id"`
	Name  string `json:"display_name"`
	Email string `json:"email"`
}

func activeUsers(ctx context.Context) ([]person, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (user person, err error) {
		return user, row.Scan(&user.ID, &user.Name, &user.Email)
	}, "SELECT id, display_name, email FROM users WHERE status = 'active' ORDER BY display_name, id LIMIT 100")
}
