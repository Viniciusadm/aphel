package leads

import (
	"net/http"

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

func routes(r *httpapi.Group) {
	const settings = "/lifecycle/settings"
	r.Get(settings, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(showSettings(r.Context()))
	})
	r.Put(settings, func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		return answering(http.StatusOK, func(r *http.Request, request *settingsRequest) (*settingsView, error) {
			return saveSettings(r.Context(), expected, request)
		})(w, r)
	})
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
	reasons.Routes(r)
	leadRoutes(r)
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
