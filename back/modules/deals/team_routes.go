package deals

import (
	"context"
	"net/http"
	"time"

	"aphel/choices"
	"aphel/contracts/configuration"
	"aphel/httpapi"
	"aphel/portable"
)

func teamRoutes(r *httpapi.Group) {
	const every, one = "/deals/{deal_id}/members", "/deals/{deal_id}/members/{member_id}"
	r.Get(every, httpapi.Finding("deal_id", showTeam))
	r.Post(every, httpapi.Changing(http.StatusCreated, "deal_id", addMember))
	r.Patch(one, func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateMemberRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateMember(r.Context(), r.PathValue("deal_id"), r.PathValue("member_id"), expected, request))
	})
	r.Delete(one, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, removeMember(r.Context(), r.PathValue("deal_id"), r.PathValue("member_id")))
	})
	roles.Routes(r)
}

const rolesSection = "deal_member_roles"

var section = &portable.Section[[]choices.Entry]{
	Name: rolesSection, Place: 170,
	Read: func(ctx context.Context) (any, error) { return roles.Entries(ctx) },
	Check: func(_ context.Context, _ *configuration.Package, content []choices.Entry, issues *portable.Issues) error {
		roles.Check(content, "", issues)
		return nil
	},
	Steps: func(ctx context.Context, _ *configuration.Package, content []choices.Entry, at time.Time) ([]portable.Step, error) {
		return roles.Steps(ctx, rolesSection, content, at)
	},
}
