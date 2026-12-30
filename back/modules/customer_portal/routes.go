package customer_portal

import (
	"net/http"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/fault"
	"aphel/httpapi"
)

const codeRequest = "customer_portal_invalid_request"

type accessQuery struct {
	Company *string `query:"company_id"`
	Person  *string `query:"person_id"`
}

type companiesQuery struct {
	Person string `query:"person_id"`
}

type grantRequest struct {
	Person  string `json:"person_id"`
	Company string `json:"company_id"`
	Role    string `json:"role"`
	Invite  bool   `json:"invite,default"`
}

type roleRequest struct {
	Role string `json:"role"`
}

func parsed(written, name string) (string, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		failure := fault.Field("invalid identifier", name, "must be a valid id")
		failure.Code = codeRequest
		return "", failure
	}
	return id, nil
}

func routes(r *httpapi.Group) {
	r.Get("/customer-portal/roles", listRoles)
	r.Get("/customer-portal/access", listAccess)
	r.Post("/customer-portal/access", grantAccess)
	r.Post("/customer-portal/access/bulk", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[bulkRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(grantMany(r.Context(), &request))
	})
	r.Patch("/customer-portal/access/{access_id}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[roleRequest](w, r)
		if err != nil {
			return err
		}
		row, err := changeRole(r.Context(), r.PathValue("access_id"), request.Role)
		return answerOne(w, r, http.StatusOK, row, err)
	})
	r.Delete("/customer-portal/access/{access_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, revoke(r.Context(), r.PathValue("access_id")))
	})
	r.Post("/customer-portal/access/{access_id}/invite", func(w http.ResponseWriter, r *http.Request) error {
		row, err := inviteAgain(r.Context(), r.PathValue("access_id"))
		return answerOne(w, r, http.StatusOK, row, err)
	})
	r.Get("/customer-portal/companies", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[companiesQuery](r)
		if err != nil {
			return err
		}
		if err := access.Require(r.Context(), canManage); err != nil {
			return err
		}
		person, err := parsed(wanted.Person, "person_id")
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(linkedCompanies(r.Context(), person))
	})
}

func answerOne(w http.ResponseWriter, r *http.Request, status int, row *grant, err error) error {
	if err != nil {
		return err
	}
	return httpapi.Answer(w, status, show(r.Context(), []grant{*row})[0])
}

func listRoles(w http.ResponseWriter, r *http.Request) error {
	if err := access.Require(r.Context(), canManage); err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(roles(r.Context()))
}

func listAccess(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	wanted, err := httpapi.Query[accessQuery](r)
	if err != nil {
		return err
	}
	if err := access.Require(ctx, canManage); err != nil {
		return err
	}
	kind, name, given, find := organizations.Record, "company_id", wanted.Company, grantsOfCompany
	if given == nil {
		kind, name, given, find = people.Record, "person_id", wanted.Person, grantsOfPerson
	}
	if given == nil {
		return fault.New(fault.Validation, codeRequest, "inform company_id or person_id")
	}
	id, err := parsed(*given, name)
	if err != nil {
		return err
	}
	if _, err := findParty(ctx, kind, id); err != nil {
		return err
	}
	rows, err := find(ctx, id)
	if err != nil {
		return err
	}
	return httpapi.Answer(w, http.StatusOK, show(ctx, rows))
}

func grantAccess(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	request, err := httpapi.Body[grantRequest](w, r)
	if err != nil {
		return err
	}
	person, err := parsed(request.Person, "person_id")
	if err != nil {
		return err
	}
	company, err := parsed(request.Company, "company_id")
	if err != nil {
		return err
	}
	row, err := give(ctx, person, company, request.Role)
	if err == nil && request.Invite {
		err = row.invite(ctx)
	}
	return answerOne(w, r, http.StatusCreated, row, err)
}
