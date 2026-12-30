package console

import (
	"net/http"

	"aphel/auth"
	"aphel/clock"
	"aphel/httpapi"
	"aphel/tenancy"
)

type inviteBody struct {
	Email string `json:"email"`
	Name  string `json:"display_name"`
}

type acceptBody struct {
	Password string `json:"password"`
}

type Invitation struct {
	Operator *Operator `json:"operator"`
	URL      string    `json:"invite_url"`
}

type Invited struct {
	Email string `json:"email"`
	Name  string `json:"display_name"`
}

func about(operator *Operator) tenancy.Details {
	return tenancy.Details{"operator_id": operator.ID, "email": operator.Email}
}

func operatorID(r *http.Request) (string, error) {
	id, valid := clock.ParseID(r.PathValue("id"))
	if !valid {
		return "", noOperator()
	}
	return id, nil
}

func (c *Console) invitation(r *http.Request, operator *Operator, token string) Invitation {
	scheme, host := "http://", r.Host
	if c.secure() {
		scheme = "https://"
	}
	if host == "" {
		host = "localhost"
	}
	return Invitation{operator, scheme + host + "/invite/" + token}
}

func (c *Console) mountOperators(r *httpapi.Group) {
	r.Get("/operators", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(c.operators().list(r.Context()))
	})
	r.Post("/operators", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[inviteBody](w, r)
		if err != nil {
			return err
		}
		operator, token, err := c.operators().invite(r.Context(), request.Email, request.Name)
		if err != nil {
			return err
		}
		c.audit(r, "operator.invited", about(operator))
		return httpapi.Answer(w, http.StatusCreated, c.invitation(r, operator, token))
	})
	r.Post("/operators/{id}/invitation", func(w http.ResponseWriter, r *http.Request) error {
		id, err := operatorID(r)
		if err != nil {
			return err
		}
		operator, token, err := c.operators().renew(r.Context(), id)
		if err != nil {
			return err
		}
		c.audit(r, "operator.invitation_renewed", about(operator))
		return httpapi.Answer(w, http.StatusOK, c.invitation(r, operator, token))
	})
	r.Post("/operators/{id}/deactivate", func(w http.ResponseWriter, r *http.Request) error {
		id, err := operatorID(r)
		if err != nil {
			return err
		}
		operator, err := c.operators().deactivate(r.Context(), &signedIn(r).operator, id)
		if err != nil {
			return err
		}
		c.audit(r, "operator.deactivated", about(operator))
		return httpapi.Answer(w, http.StatusOK, operator)
	})
	r.Open(http.MethodGet, "/invitations/{token}", func(w http.ResponseWriter, r *http.Request) error {
		invited, err := c.operators().invited(r.Context(), auth.TokenDigest(r.PathValue("token")))
		if err != nil {
			return err
		}
		return httpapi.Answer(w, http.StatusOK, Invited{invited.Email, invited.Name})
	})
	r.Open(http.MethodPost, "/invitations/{token}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[acceptBody](w, r)
		if err != nil {
			return err
		}
		operator, err := c.operators().accept(r.Context(), r.PathValue("token"), request.Password)
		if err != nil {
			return err
		}
		c.Control.Audit(r.Context(), c.as(r, operator), "operator.invitation_accepted", nil, tenancy.Details{"email": operator.Email})
		return c.enter(w, r, operator, http.StatusCreated)
	})
}
