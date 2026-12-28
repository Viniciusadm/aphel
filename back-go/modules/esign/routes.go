package esign

import (
	"context"
	"net/http"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/fault"
	"aphel/httpapi"
)

const legalNotice = "Sem validade jurídica própria: a validade da assinatura é a do provedor escolhido."

var groups = map[string][]string{
	"pending":   {statusQueued, statusSending, statusSent, statusCancelPending, statusCancelling},
	"completed": {statusCompleted},
	"failed":    {statusFailed, statusUnknown, statusRefused, statusExpired},
}

func routes(r *httpapi.Group) {
	r.Get("/esign/status", httpapi.Listing(status))
	r.Get("/esign/queue", queue)
	r.Get("/esign/requests", list)
	r.Post("/esign/requests", httpapi.Taking(http.StatusCreated, func(ctx context.Context, written writtenRequest) (*request, error) {
		return sendWritten(ctx, written, false)
	}))
	r.Get("/esign/requests/{request_id}", httpapi.Finding("request_id", show))
	r.Post("/esign/requests/{request_id}/cancel", httpapi.Finding("request_id", cancel))
	r.Post("/esign/requests/{request_id}/email", httpapi.Changing(http.StatusOK, "request_id", emailSigned))
	r.Get("/esign/check", check)
}

func requireViewer(ctx context.Context) error {
	if access.Require(ctx, canView) == nil {
		return nil
	}
	return access.Require(ctx, canSend)
}

func sendWritten(ctx context.Context, written writtenRequest, selfSigning bool) (*request, error) {
	if err := access.Require(ctx, canSend); err != nil {
		return nil, err
	}
	asked, err := written.sending(selfSigning)
	if err != nil {
		return nil, err
	}
	return send(ctx, asked)
}

type statusAnswer struct {
	Configured  bool       `json:"configured"`
	Providers   []provider `json:"providers"`
	LegalNotice string     `json:"legal_notice"`
}

func status(ctx context.Context) (*statusAnswer, error) {
	if err := requireViewer(ctx); err != nil {
		return nil, err
	}
	known, err := providers(ctx)
	return &statusAnswer{len(known) > 0, known, legalNotice}, err
}

func show(ctx context.Context, id string) (*request, error) {
	if err := requireViewer(ctx); err != nil {
		return nil, err
	}
	found, err := openRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	complete, err := withSigners(ctx, *found)
	if err != nil {
		return nil, err
	}
	return &complete[0], nil
}

type listQuery struct {
	RecordType string `query:"record_type"`
	RecordID   string `query:"record_id"`
}

func list(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	asked, err := httpapi.Query[listQuery](r)
	if err != nil {
		return fault.New(fault.Validation, codeInvalid, err.Error())
	}
	if err := requireViewer(ctx); err != nil {
		return err
	}
	record, err := recordOf(asked.RecordType, asked.RecordID, "record_id")
	if err != nil {
		return err
	}
	if err := requireReadable(ctx, record, recordMissing); err != nil {
		return err
	}
	found, err := requestsOf(ctx, record)
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(withSigners(ctx, found...))
}

type queueQuery struct {
	Group  *string `query:"group"`
	Search *string `query:"search"`
}

type queueItem struct {
	Title   string  `json:"record_title"`
	Request request `json:"request"`
}

func queue(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	asked, err := httpapi.Query[queueQuery](r)
	if err != nil {
		return err
	}
	if err := requireViewer(ctx); err != nil {
		return err
	}
	group := "pending"
	if asked.Group != nil {
		group = *asked.Group
	}
	statuses, known := groups[group]
	if !known {
		return invalid("invalid group", fault.Violation{Field: "group", Message: "must be pending, completed or failed"})
	}
	found, total, err := requestsIn(ctx, statuses, trimmed(asked.Search), page.Offset(), page.Size)
	if err != nil {
		return err
	}
	items, err := visible(ctx, found)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, items)
}

func visible(ctx context.Context, found []request) ([]queueItem, error) {
	titles, err := readableTitles(ctx, found)
	if err != nil {
		return nil, err
	}
	var readable []request
	for _, one := range found {
		if _, seen := titles[one.record()]; seen {
			readable = append(readable, one)
		}
	}
	complete, err := withSigners(ctx, readable...)
	items := make([]queueItem, len(complete))
	for index, one := range complete {
		items[index] = queueItem{titles[one.record()], one}
	}
	return items, err
}

type checkQuery struct {
	RecordType string  `query:"record_type"`
	RecordID   string  `query:"record_id"`
	Provider   *string `query:"provider"`
}

type checkAnswer struct {
	Signers []string `json:"signers"`
}

func check(w http.ResponseWriter, r *http.Request) error {
	asked, err := httpapi.Query[checkQuery](r)
	if err != nil {
		return err
	}
	if err := access.Require(r.Context(), canSend); err != nil {
		return err
	}
	record, err := recordOf(asked.RecordType, asked.RecordID, "record_id")
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(whoSigns(r.Context(), record, asked.Provider))
}

func whoSigns(ctx context.Context, record change.Ref, asked *string) (*checkAnswer, error) {
	by, err := choose(ctx, asked, false)
	if err != nil {
		return nil, err
	}
	if err := requireReadable(ctx, record, recordMissing); err != nil {
		return nil, err
	}
	answer := &checkAnswer{Signers: []string{}}
	if !by.SelfSigning {
		return answer, nil
	}
	planned, err := by.plan(ctx, record)
	for _, one := range planned {
		answer.Signers = append(answer.Signers, strings.Clone(one.Name))
	}
	return answer, err
}
