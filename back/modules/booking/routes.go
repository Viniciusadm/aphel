package booking

import (
	"context"
	"net/http"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/limit"
)

const public, token = "/public/book/{slug}", "/public/book/manage/{token}"

func routes(r *httpapi.Group) {
	r.Get("/booking/availability", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[userQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(availabilityOf(r.Context(), wanted.UserID))
	})
	r.Put("/booking/availability", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		wanted, err := httpapi.Query[userQuery](r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[availabilityRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(saveAvailability(r.Context(), wanted.UserID, expected, &request))
	})
	r.Get("/booking/contact-fields", func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), canManage); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(contactFields(r.Context()))
	})
	r.Get("/booking/distribution-rules", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(activeRules(r.Context()))
	})
	typeRoutes(r)
	bookingRoutes(r)
	publicRoutes(r)
	tokenRoutes(r)
}

type userQuery struct {
	UserID *string `query:"user_id"`
}

func typeRoutes(r *httpapi.Group) {
	const every, one = "/booking/meeting-types", "/booking/meeting-types/{meeting_type_id}"
	r.Get(every, func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := typePage(r.Context(), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post(every, func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[typeRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createType(r.Context(), &request))
	})
	r.Get(one, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(getType(r.Context(), r.PathValue("meeting_type_id")))
	})
	r.Patch(one, func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[typeRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateType(r.Context(), r.PathValue("meeting_type_id"), expected, &request))
	})
	r.Delete(one, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, deleteType(r.Context(), r.PathValue("meeting_type_id")))
	})
}

func bookingRoutes(r *httpapi.Group) {
	r.Get("/booking/bookings", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted, err := httpapi.CheckedQuery[listQuery](r)
		if err != nil {
			return err
		}
		found, total, err := bookingPage(r.Context(), &wanted, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/booking/bookings/{booking_id}/cancel", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[cancelRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(cancelAsHost(r.Context(), r.PathValue("booking_id"), request.Reason))
	})
}

func guest(r *http.Request, limiter limit.Limiter) (context.Context, error) {
	ctx, address := access.With(r.Context(), access.System()), "unknown"
	if known := change.From(ctx).IP; known != nil {
		address = *known
	}
	return ctx, limiter.Check(ctx, address, tooMany)
}

func (q *windowQuery) window() (window, error) {
	from, starts := parseInstant(q.From)
	to, ends := parseInstant(q.To)
	if !starts || !ends {
		return window{}, fault.Field("invalid window", "from", "from and to must be RFC 3339 instants")
	}
	return window{from, to}, nil
}

func answerSlots(name string, find func(context.Context, string, window) (*freeSlots, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		written, err := httpapi.Query[windowQuery](r)
		if err != nil {
			return err
		}
		ctx, err := guest(r, viewLimit)
		if err != nil {
			return err
		}
		wanted, err := written.window()
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(find(ctx, r.PathValue(name), wanted))
	}
}

func publicRoutes(r *httpapi.Group) {
	r.Open(http.MethodGet, public, func(w http.ResponseWriter, r *http.Request) error {
		ctx, err := guest(r, viewLimit)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(publicTypeOf(ctx, r.PathValue("slug")))
	})
	r.Open(http.MethodGet, public+"/slots", answerSlots("slug", slotsOf))
	r.Open(http.MethodPost, public, func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[bookRequest](w, r)
		if err != nil {
			return err
		}
		ctx, err := guest(r, addressLimit)
		if err != nil {
			return err
		}
		slug := r.PathValue("slug")
		if err := linkLimit.Check(ctx, strings.ToLower(strings.TrimSpace(slug)), tooMany); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(book(ctx, slug, &request))
	})
}

func tokenRoutes(r *httpapi.Group) {
	r.Open(http.MethodGet, token, func(w http.ResponseWriter, r *http.Request) error {
		ctx, err := guest(r, viewLimit)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(manage(ctx, r.PathValue("token")))
	})
	r.Open(http.MethodGet, token+"/slots", answerSlots("token", slotsToMove))
	r.Open(http.MethodPost, token+"/reschedule", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[moveRequest](w, r)
		if err != nil {
			return err
		}
		ctx, err := guest(r, changeLimit)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(move(ctx, r.PathValue("token"), request.StartsAt))
	})
	r.Open(http.MethodPost, token+"/cancel", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[cancelRequest](w, r)
		if err != nil {
			return err
		}
		ctx, err := guest(r, changeLimit)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(cancelAsGuest(ctx, r.PathValue("token"), request.Reason))
	})
}
