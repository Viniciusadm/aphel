package identity

import "net/http"

func PasswordProblem(password string) string { return passwordProblem(password) }

func (g *Gate) Admit(w http.ResponseWriter, r *http.Request, email, password string) error {
	signed, err := login(r.Context(), g.App, email, password, g.Client(r))
	if err != nil {
		return err
	}
	return g.answer(w, r, http.StatusCreated, signed)
}
