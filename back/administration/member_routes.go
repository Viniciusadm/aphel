package administration

import (
	"context"
	"net/http"
	"time"

	"aphel/httpapi"
)

func memberRoutes(r *httpapi.Group) {
	r.Get("/members", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := listMembers(r.Context(), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/members/invitations", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[InviteMemberRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(inviteMember(r.Context(), request))
	})
	r.Get("/members/{user_id}", onMember(findMember))
	r.Delete("/members/{user_id}", endMember(removeMember))
	r.Delete("/members/{user_id}/invitation", endMember(cancelInvitation))
	r.Post("/members/{user_id}/resend-invitation", onMember(resendInvitation))
	r.Post("/members/{user_id}/password-reset", onMember(resetMemberPassword))
	r.Post("/members/{user_id}/suspend", onMember(suspendMember))
	r.Post("/members/{user_id}/reactivate", onMember(reactivateMember))
	r.Patch("/members/{user_id}", changeMember(changeRole))
	r.Put("/members/{user_id}/additional-roles", changeMember(changeAdditionalRoles))
	r.Put("/members/{user_id}/teams", changeMember(changeTeams))
	r.Put("/members/{user_id}/email", changeMember(changeEmail))
}

func onMember[T any](act func(ctx context.Context, id string) (*T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(act(r.Context(), r.PathValue("user_id")))
	}
}

func endMember(act func(ctx context.Context, id string) error) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, act(r.Context(), r.PathValue("user_id")))
	}
}

func changeMember[T, R any](act func(ctx context.Context, id string, expected *time.Time, agent *string, request T) (*R, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[T](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(act(r.Context(), r.PathValue("user_id"), expected, httpapi.UserAgent(r), request))
	}
}
