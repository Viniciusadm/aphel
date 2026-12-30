package administration

import (
	"context"
	"fmt"
	"net/http"
	"unicode/utf8"

	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/tenant"
)

const longestSearch = 100

type directoryQuery struct {
	Search *string `query:"search"`
}

type directoryUser struct {
	ID    string `json:"id"`
	Name  string `json:"display_name"`
	Email string `json:"email"`
}

type directoryTeam struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id"`
}

func directoryRoutes(r *httpapi.Group) {
	r.Get("/users", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		query, err := httpapi.Query[directoryQuery](r)
		if err != nil {
			return err
		}
		found, total, err := searchUsers(r.Context(), httpapi.Trimmed(query.Search), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Get("/directory/teams", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(everyTeam(r.Context()))
	})
}

func searchUsers(ctx context.Context, search string, page httpapi.Page) ([]directoryUser, int, error) {
	if utf8.RuneCountInString(search) > longestSearch {
		return nil, 0, fault.New(fault.Validation, "", fmt.Sprintf("search must have at most %d characters", longestSearch))
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	matching := func(columns string) *database.Statement {
		statement := database.NewStatement("SELECT " + columns + " FROM users u WHERE u.status = 'active'")
		if search != "" {
			statement.Add(" AND (").AddLike("u.display_name", search).Add(" OR ").AddLike("u.email", search).Add(")")
		}
		return statement
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], matching("COUNT(*)"))
	if err != nil {
		return nil, 0, err
	}
	found, err := database.Select(ctx, db, func(row database.Row) (user directoryUser, err error) {
		return user, row.Scan(&user.ID, &user.Name, &user.Email)
	}, matching("u.id, u.display_name, u.email").Add(" ORDER BY u.display_name, u.id LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

func everyTeam(ctx context.Context) ([]directoryTeam, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, func(row database.Row) (team directoryTeam, err error) {
		return team, row.Scan(&team.ID, &team.Name, &team.ParentID)
	}, "SELECT id, name, parent_team_id FROM teams ORDER BY name, id")
	return append([]directoryTeam{}, found...), err
}
