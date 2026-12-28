package telephony

import (
	"context"
	"net/http"

	"aphel/httpapi"
	"aphel/record"
)

type outcomeQuery struct {
	WithInactive *bool `query:"include_inactive"`
}

type sessionQuery struct {
	Active *bool `query:"active"`
}

func routes(r *httpapi.Group) {
	callRoutes(r)
	outcomeRoutes(r)
	sessionRoutes(r)
}

func callRoutes(r *httpapi.Group) {
	r.Post("/telephony", httpapi.Taking(http.StatusCreated, func(ctx context.Context, request logRequest) (record.Values, error) {
		return logCall(ctx, &request, false)
	}))
	r.Patch("/telephony/{activity_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(revise(r.Context(), r.PathValue("activity_id"), &request, expected))
	})
	r.Get("/telephony/{activity_id}/recording", httpapi.Finding("activity_id", recordingOf))
	r.Post("/telephony/events", httpapi.Taking(http.StatusOK, func(ctx context.Context, request eventRequest) (record.Values, error) {
		return recordEvent(ctx, &request)
	}))
	r.Get("/telephony/providers", httpapi.Listing(listProviders))
	r.Post("/telephony/start", httpapi.Taking(http.StatusOK, startCall))
	r.Get("/telephony/report", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[reportQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(reportCalls(r.Context(), &wanted))
	})
}

func outcomeRoutes(r *httpapi.Group) {
	r.Get("/telephony/outcomes", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[outcomeQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(listOutcomes(r.Context(), wanted.WithInactive != nil && *wanted.WithInactive))
	})
	r.Post("/telephony/outcomes", httpapi.Taking(http.StatusCreated, createOutcome))
	r.Patch("/telephony/outcomes/{outcome_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateOutcomeRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateOutcome(r.Context(), r.PathValue("outcome_id"), request, expected))
	})
	r.Put("/telephony/outcomes/order", httpapi.Taking(http.StatusOK, func(ctx context.Context, request orderRequest) ([]outcome, error) {
		return reorderOutcomes(ctx, request.IDs)
	}))
}

func sessionRoutes(r *httpapi.Group) {
	const name, one = "session_id", "/telephony/sessions/{session_id}"
	r.Get("/telephony/sessions", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted, err := httpapi.Query[sessionQuery](r)
		if err != nil {
			return err
		}
		total, found, err := listSessions(r.Context(), wanted.Active != nil && *wanted.Active, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/telephony/sessions", httpapi.Taking(http.StatusCreated, startSession))
	r.Get(one, httpapi.Finding(name, getSession))
	r.Get(one+"/items", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		total, found, err := listItems(r.Context(), r.PathValue(name), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post(one+"/calls", httpapi.Changing(http.StatusCreated, name, logInSession))
	r.Post(one+"/skip", httpapi.Changing(http.StatusOK, name, skipInSession))
	r.Post(one+"/cursor", httpapi.Changing(http.StatusOK, name, moveSession))
	r.Post(one+"/finish", httpapi.Finding(name, finishSession))
}
