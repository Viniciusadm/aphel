package sequences

import (
	"context"
	"net/http"

	"aphel/clock"
	"aphel/contracts/sequences"
	"aphel/fault"
	"aphel/httpapi"
)

type statusQuery struct {
	Status *status `query:"status"`
}

type enrollmentQuery struct {
	SequenceID *string `query:"sequence_id"`
	ContactID  *string `query:"contact_id"`
	Status     *status `query:"status"`
}

func routes(r *httpapi.Group) {
	const name, one = "sequence_id", "/sequences/{sequence_id}"
	r.Get("/sequences", listSequences)
	r.Post("/sequences", httpapi.Taking(http.StatusCreated, create))
	r.Get(one, httpapi.Finding(name, get))
	r.Patch(one, func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[sequenceRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue(name), &request, expected))
	})
	r.Delete(one, httpapi.Removing(name, remove))
	r.Get(one+"/metrics", httpapi.Finding(name, measure))
	r.Get(one+"/enrollments", enrollmentsOfSequence)
	r.Post(one+"/enrollments", httpapi.Changing(http.StatusCreated, name, func(ctx context.Context, id string, request enrollRequest) (*enrollment, error) {
		return enroll(ctx, &sequences.Enroll{
			SequenceID: id, ContactID: request.ContactID, RecordType: request.RecordType, MailboxID: request.MailboxID, Source: sequences.Manual,
		})
	}))
	const enrollment = "enrollment_id"
	r.Get("/sequence-enrollments", everyEnrollment)
	r.Post("/sequence-enrollments/{enrollment_id}/pause", httpapi.Finding(enrollment, pause))
	r.Post("/sequence-enrollments/{enrollment_id}/resume", httpapi.Finding(enrollment, resume))
	r.Post("/sequence-enrollments/{enrollment_id}/exit", httpapi.Finding(enrollment, leave))
}

func listSequences(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.Query[listQuery](r)
	if err != nil {
		return err
	}
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	total, found, err := list(r.Context(), &wanted, page.Offset(), page.Size)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

func enrollmentsOfSequence(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	wanted, err := httpapi.CheckedQuery[statusQuery](r)
	if err != nil {
		return err
	}
	if _, err := readable(r.Context()); err != nil {
		return err
	}
	followed, err := find(r.Context(), r.PathValue("sequence_id"))
	if err != nil {
		return err
	}
	return answerEnrollments(w, r, page, &enrollmentFilter{SequenceID: followed.ID, Status: wanted.Status})
}

func answerEnrollments(w http.ResponseWriter, r *http.Request, page httpapi.Page, wanted *enrollmentFilter) error {
	total, found, err := listEnrollments(r.Context(), wanted, page)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

func everyEnrollment(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	query, err := httpapi.CheckedQuery[enrollmentQuery](r)
	if err != nil {
		return err
	}
	wanted := &enrollmentFilter{Status: query.Status}
	for _, part := range []struct {
		name    string
		written *string
		target  *string
	}{{"sequence_id", query.SequenceID, &wanted.SequenceID}, {"contact_id", query.ContactID, &wanted.ContactID}} {
		written := httpapi.Trimmed(part.written)
		if written == "" {
			continue
		}
		id, valid := clock.ParseID(written)
		if !valid {
			return fault.New(fault.Validation, "", part.name+" must be a UUID")
		}
		*part.target = id
	}
	return answerEnrollments(w, r, page, wanted)
}
