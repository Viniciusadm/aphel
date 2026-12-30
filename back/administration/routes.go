package administration

import (
	"net/http"

	"aphel/httpapi"
)

func Mount(r *httpapi.Group) {
	r.Get("/permissions", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listPermissions(r.Context()))
	})
	roleRoutes(r)
	teamRoutes(r)
	memberRoutes(r)
	directoryRoutes(r)
}

func roleRoutes(r *httpapi.Group) {
	r.Get("/roles", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := listRoles(r.Context(), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/roles", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CreateRoleRequest](w, r)
		if err != nil {
			return err
		}
		role, err := createRole(r.Context(), request)
		return httpapi.Respond(w, http.StatusCreated)(answerRole(r.Context(), role, err))
	})
	r.Get("/roles/{role_id}", func(w http.ResponseWriter, r *http.Request) error {
		role, err := findRole(r.Context(), r.PathValue("role_id"))
		return httpapi.Respond(w, http.StatusOK)(answerRole(r.Context(), role, err))
	})
	r.Patch("/roles/{role_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[UpdateRoleRequest](w, r)
		if err != nil {
			return err
		}
		role, err := updateRole(r.Context(), r.PathValue("role_id"), expected, request)
		return httpapi.Respond(w, http.StatusOK)(answerRole(r.Context(), role, err))
	})
	r.Delete("/roles/{role_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, deleteRole(r.Context(), r.PathValue("role_id")))
	})
}

func teamRoutes(r *httpapi.Group) {
	r.Get("/teams", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := listTeams(r.Context(), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/teams", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[TeamRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createTeam(r.Context(), request))
	})
	r.Get("/teams/{team_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(findTeam(r.Context(), r.PathValue("team_id")))
	})
	r.Patch("/teams/{team_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[UpdateTeamRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateTeam(r.Context(), r.PathValue("team_id"), expected, request))
	})
	r.Delete("/teams/{team_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, deleteTeam(r.Context(), r.PathValue("team_id")))
	})
}
