package leads

import (
	"context"
	"net/http"
	"time"

	"aphel/httpapi"
)

func answering[I, O any](status int, work func(r *http.Request, request *I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[I](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, status)(work(r, &request))
	}
}

func versioned[I, O any](work func(ctx context.Context, id string, expected *time.Time, request *I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		return answering(http.StatusOK, func(r *http.Request, request *I) (O, error) {
			return work(r.Context(), r.PathValue("reason_id"), expected, request)
		})(w, r)
	}
}

func routes(r *httpapi.Group) {
	const settings = "/lifecycle/settings"
	r.Get(settings, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(showSettings(r.Context()))
	})
	r.Put(settings, versioned(func(ctx context.Context, _ string, expected *time.Time, request *settingsRequest) (*settingsView, error) {
		return saveSettings(ctx, expected, request)
	}))
	r.Get("/lifecycle/history/{record_type}/{record_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(historyOf(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	})
	r.Get("/lifecycle/report", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[reportParameters](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(report(r.Context(), &wanted))
	})
	reasonRoutes(r)
	leadRoutes(r)
}

func reasonRoutes(r *httpapi.Group) {
	const every, one = "/lead-disqualification-reasons", "/lead-disqualification-reasons/{reason_id}"
	r.Get(every, func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[struct {
			Inactive *bool `query:"include_inactive"`
		}](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(listReasons(r.Context(), wanted.Inactive != nil && *wanted.Inactive))
	})
	r.Post(every, answering(http.StatusCreated, func(r *http.Request, request *createReasonRequest) (*Reason, error) {
		return createReason(r.Context(), request)
	}))
	r.Put(every+"/order", answering(http.StatusOK, func(r *http.Request, request *orderRequest) ([]Reason, error) {
		return reorderReasons(r.Context(), request)
	}))
	r.Patch(one, versioned(updateReason))
	r.Delete(one, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, deleteReason(r.Context(), r.PathValue("reason_id")))
	})
}

func leadRoutes(r *httpapi.Group) {
	const lead, contact = "/leads/{contact_id}/", "contact_id"
	r.Post(lead+"qualify", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(qualify(r.Context(), r.PathValue(contact)))
	})
	r.Post(lead+"disqualify", answering(http.StatusOK, func(r *http.Request, request *disqualifyRequest) (*outcome, error) {
		return disqualify(r.Context(), r.PathValue(contact), request)
	}))
	r.Post(lead+"convert", answering(http.StatusOK, func(r *http.Request, request *convertRequest) (*outcome, error) {
		return convert(r.Context(), r.PathValue(contact), request)
	}))
}
