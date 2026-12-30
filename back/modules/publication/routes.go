package publication

import (
	"context"
	"net/http"
	"time"

	"aphel/contracts/publication"
	"aphel/httpapi"
	"aphel/payload"
)

func (r *revision) shown(whole bool) *publication.Revision {
	if r == nil {
		return nil
	}
	shown := &publication.Revision{
		ID: r.ID, RecordType: r.RecordType, RecordID: r.RecordID, Number: r.Number, Format: r.Format, PayloadHash: r.PayloadHash, DraftVersion: r.DraftVersion,
		Note: r.Note, Title: r.title, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
	}
	if whole {
		shown.Payload = r.Payload
	}
	return shown
}

func (r *request) shown() *publication.Request {
	if r == nil {
		return nil
	}
	return &publication.Request{
		ID: r.ID, RecordType: r.RecordType, RecordID: r.RecordID, Action: r.Action, RevisionID: r.RevisionID, Generation: r.Generation, Status: r.Status,
		RunAt: r.RunAt, RequestedBy: r.RequestedBy, ReasonCode: r.Reason, CreatedAt: r.CreatedAt, CompletedAt: r.CompletedAt,
	}
}

func answered(found *request, err error) (*publication.Request, error) {
	if err != nil {
		return nil, err
	}
	return found.shown(), nil
}

func whole(found *revision, err error) (*publication.Revision, error) {
	if err != nil {
		return nil, err
	}
	return found.shown(true), nil
}

func status(ctx context.Context, kind, id string) (*publication.Status, error) {
	of, err := writtenTarget(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	found, err := overviewOf(ctx, of.record)
	if err != nil {
		return nil, err
	}
	shown := &publication.Status{RecordType: of.record.Type, RecordID: of.record.ID, Active: found.active.shown(false), Requests: make([]publication.Request, len(found.requests))}
	if found.subject != nil {
		shown.Generation, shown.FirstPublishedAt = found.subject.Generation, found.subject.FirstPublished
	}
	for index := range found.requests {
		shown.Requests[index] = *found.requests[index].shown()
	}
	return shown, nil
}

func pageOfRevisions(ctx context.Context, kind, id string, limit, offset int) (*publication.RevisionPage, error) {
	of, err := writtenTarget(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	found, total, err := revisionPage(ctx, of.record, of.entity.Title, limit, offset)
	page := &publication.RevisionPage{Data: make([]publication.Revision, len(found)), Total: total}
	for index := range found {
		page.Data[index] = *found[index].shown(false)
	}
	return page, err
}

type recordQuery struct {
	RecordType string `query:"record_type"`
	RecordID   string `query:"record_id"`
}

type statusesQuery struct {
	RecordType string `query:"record_type"`
	RecordIDs  string `query:"record_ids"`
}

type restoreBody struct {
	_               payload.Strict
	ExpectedVersion *time.Time `json:"expected_version"`
}

func routes(r *httpapi.Group) {
	r.Get("/publication/revisions", listRevisions)
	r.Post("/publication/revisions", func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[publication.CaptureInput](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(whole(capture(r.Context(), input)))
	})
	r.Get("/publication/revisions/{id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(whole(readRevision(r.Context(), r.PathValue("id"))))
	})
	r.Post("/publication/revisions/{id}/restore", func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[restoreBody](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(restore(r.Context(), publication.RestoreInput{RevisionID: r.PathValue("id"), ExpectedVersion: input.ExpectedVersion}))
	})
	r.Post("/publication/requests", func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[publication.RequestInput](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(answered(requestPublication(r.Context(), input)))
	})
	r.Post("/publication/withdrawals", func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[publication.WithdrawInput](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(answered(withdraw(r.Context(), input)))
	})
	r.Post("/publication/requests/{id}/cancel", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(answered(cancel(r.Context(), r.PathValue("id"))))
	})
	r.Post("/publication/requests/{id}/retry", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(answered(retry(r.Context(), r.PathValue("id"))))
	})
	r.Get("/publication/status", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[recordQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(status(r.Context(), wanted.RecordType, wanted.RecordID))
	})
	r.Get("/publication/statuses", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[statusesQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(statuses(r.Context(), wanted.RecordType, wanted.RecordIDs))
	})
}

func listRevisions(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.Query[recordQuery](r)
	if err != nil {
		return err
	}
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	found, err := pageOfRevisions(r.Context(), wanted.RecordType, wanted.RecordID, page.Size, page.Offset())
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, found.Total, found.Data)
}
