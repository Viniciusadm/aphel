package incoming

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/limit"
)

const mostPerMinute = 120

var receiving = limit.Limiter{Scope: "webhooks.incoming", Limit: mostPerMinute, Window: time.Minute}

type requestQuery struct {
	Status *status `query:"status"`
}

func Routes(r *httpapi.Group) {
	r.Get("/incoming-webhooks", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, err := list(r.Context())
		if err != nil {
			return err
		}
		return httpapi.Paginate(w, page, found)
	})
	r.Post("/incoming-webhooks", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[createRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), request))
	})
	r.Get("/incoming-webhooks/targets", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(targets(r.Context()))
	})
	r.Get("/incoming-webhooks/{webhook_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("webhook_id")))
	})
	r.Patch("/incoming-webhooks/{webhook_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("webhook_id"), request, expected))
	})
	r.Delete("/incoming-webhooks/{webhook_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("webhook_id")))
	})
	r.Post("/incoming-webhooks/{webhook_id}/regenerate-token", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(regenerate(r.Context(), r.PathValue("webhook_id")))
	})
	r.Post("/incoming-webhooks/{webhook_id}/signing-secret", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(rotateSecret(r.Context(), r.PathValue("webhook_id")))
	})
	r.Delete("/incoming-webhooks/{webhook_id}/signing-secret", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, removeSecret(r.Context(), r.PathValue("webhook_id")))
	})
	r.Get("/incoming-webhooks/{webhook_id}/requests", listRequests)
	r.Get("/incoming-webhooks/{webhook_id}/requests/{request_id}", showRequest)
	r.Open(http.MethodPost, "/hooks/{token}", hook)
}

func listRequests(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	wanted, err := httpapi.CheckedQuery[requestQuery](r)
	if err != nil {
		return err
	}
	webhook, err := get(r.Context(), r.PathValue("webhook_id"))
	if err != nil {
		return err
	}
	found, total, err := requestsOf(r.Context(), webhook.ID, wanted, page)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

func showRequest(w http.ResponseWriter, r *http.Request) error {
	webhook, err := get(r.Context(), r.PathValue("webhook_id"))
	if err != nil {
		return err
	}
	var found *detailed
	if id, valid := clock.ParseID(strings.TrimSpace(r.PathValue("request_id"))); valid {
		if found, err = findRequest(r.Context(), webhook.ID, id); err != nil {
			return err
		}
	}
	if found == nil {
		return fault.New(fault.NotFound, codeRequestNotFound, "incoming webhook request was not found")
	}
	return httpapi.Answer(w, http.StatusOK, found)
}

func readDelivery(w http.ResponseWriter, r *http.Request) *delivery {
	sent := &delivery{
		signature: r.Header.Get("X-Aphel-Signature"), id: r.Header.Get("X-Aphel-Delivery"), headers: headersToLog(r.Header), ip: identity.ClientOf(r.Context()).IP,
	}
	if kinds := r.Header.Values("Content-Type"); len(kinds) > 0 {
		sent.contentType = &kinds[0]
	}
	if r.ContentLength >= 0 {
		sent.headers["content-length"] = strconv.FormatInt(r.ContentLength, 10)
	}
	body, err := httpapi.ReadAll(w, r, largestBody)
	sent.body, sent.readable, sent.size = body, err == nil, int64(len(body))
	if !sent.readable {
		sent.size = max(r.ContentLength, 0)
	}
	return sent
}

func hook(w http.ResponseWriter, r *http.Request) error {
	token := r.PathValue("token")
	if err := receiving.Check(r.Context(), token, "too many requests for this webhook; wait a little and try again"); err != nil {
		return err
	}
	logged, refused, err := receive(access.With(r.Context(), access.System()), token, readDelivery(w, r))
	switch {
	case err != nil:
		return err
	case refused == nil:
		return httpapi.Answer(w, http.StatusOK, map[string]any{"request_id": logged.ID, "status": logged.Status})
	}
	details := map[string]any{"request_id": logged.ID}
	if len(refused.fields) > 0 {
		details["fields"] = refused.fields
	}
	return httpapi.JSON(w, refused.status, map[string]any{"error": map[string]any{"code": refused.code, "message": refused.message, "details": details}})
}
