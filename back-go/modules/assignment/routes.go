package assignment

import (
	"context"
	"net/http"

	"aphel/httpapi"
)

func routes(r *httpapi.Group) {
	const every, one = "/assignment/rules", "/assignment/rules/{rule_id}"
	r.Get("/assignment/targets", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(targets(r.Context()))
	})
	r.Get("/assignment/assignments", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted, err := httpapi.CheckedQuery[entryQuery](r)
		if err != nil {
			return err
		}
		return paged(w, r, page, &wanted, entries)
	})
	r.Get(every, func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[ruleQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		return paged(w, r, page, &wanted, list)
	})
	r.Post(every, func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[saveRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), &request))
	})
	r.Get(one, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("rule_id")))
	})
	r.Patch(one, func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[saveRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("rule_id"), expected, &request))
	})
	r.Delete(one, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("rule_id")))
	})
	r.Post(one+"/simulate", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[simulateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(simulate(r.Context(), r.PathValue("rule_id"), &request))
	})
}

func paged[Q, T any](w http.ResponseWriter, r *http.Request, page httpapi.Page, wanted *Q, read func(context.Context, *Q, httpapi.Page) ([]T, int, error)) error {
	found, total, err := read(r.Context(), wanted, page)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}
