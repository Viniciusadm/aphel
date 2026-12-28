package identity

import (
	"context"
	"net/http"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/limit"
	"aphel/tenant"
)

const (
	policyNone     = "none"
	policyAdmins   = "admins"
	policyEveryone = "everyone"

	policyChanged  = "organization.two_factor_policy_changed"
	organizationID = "00000000-0000-0000-0000-000000000000"
)

var twoFactorLimit = limit.Limiter{Scope: "auth.two_factor", Limit: 10, Window: 15 * time.Minute}

type CodeRequest struct {
	Code string `json:"code"`
}

type DisableTwoFactorRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

type RegenerateRecoveryCodesRequest struct {
	Password *string `json:"password"`
	Code     *string `json:"code"`
}

type TwoFactorPolicy string

func (TwoFactorPolicy) Choices() []string {
	return []string{policyNone, policyAdmins, policyEveryone}
}

type UpdateTwoFactorPolicyRequest struct {
	Policy TwoFactorPolicy `json:"policy"`
}

type policyAnswer struct {
	Policy  string `json:"policy"`
	Missing int    `json:"members_without_two_factor"`
}

type sessionHandler func(w http.ResponseWriter, r *http.Request, session *Session) error

func (g *Gate) withSession(handle sessionHandler) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		session, err := g.Session(r)
		if err != nil {
			return err
		}
		return handle(w, r, session)
	}
}

func managed[T any](handle func(r *http.Request, session *Session, request T) (any, error)) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session *Session) error {
		request, err := httpapi.Body[T](w, r)
		if err != nil {
			return err
		}
		if err := twoFactorLimit.Check(r.Context(), "manage|"+session.User.ID, tooManyAttempts); err != nil {
			return err
		}
		answer, err := handle(r, session, request)
		if err != nil || answer == nil {
			return httpapi.Done(w, err)
		}
		return httpapi.Answer(w, http.StatusOK, answer)
	}
}

func (g *Gate) mountTwoFactor(routes *httpapi.Group) {
	routes.Open(http.MethodPost, "/auth/two-factor/challenge", g.challenge)
	routes.Open(http.MethodGet, "/two-factor", g.withSession(func(w http.ResponseWriter, r *http.Request, session *Session) error {
		return httpapi.Respond(w, http.StatusOK)(twoFactorStatus(r.Context(), session.User.ID))
	}))
	routes.Open(http.MethodPost, "/two-factor/setup", g.withSession(func(w http.ResponseWriter, r *http.Request, session *Session) error {
		return httpapi.Respond(w, http.StatusOK)(beginSetup(r.Context(), session))
	}))
	routes.Open(http.MethodPost, "/two-factor/confirm", g.withSession(managed(func(r *http.Request, session *Session, request CodeRequest) (any, error) {
		return confirmSetup(r.Context(), session.User.ID, request.Code, g.Client(r))
	})))
	routes.Open(http.MethodPost, "/two-factor/disable", g.withSession(managed(func(r *http.Request, session *Session, request DisableTwoFactorRequest) (any, error) {
		return nil, disableTwoFactor(r.Context(), session.User.ID, request, g.Client(r))
	})))
	routes.Open(http.MethodPost, "/two-factor/recovery-codes", g.withSession(managed(func(r *http.Request, session *Session, request RegenerateRecoveryCodesRequest) (any, error) {
		return regenerateCodes(r.Context(), session.User.ID, request, g.Client(r))
	})))
	routes.Get("/organization/two-factor-policy", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(findPolicy(r.Context()))
	})
	routes.Put("/organization/two-factor-policy", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[UpdateTwoFactorPolicyRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updatePolicy(r.Context(), string(request.Policy)))
	})
}

func (g *Gate) challenge(w http.ResponseWriter, r *http.Request) error {
	request, err := httpapi.Body[CodeRequest](w, r)
	if err != nil {
		return err
	}
	token, err := sessionToken(r)
	if err != nil {
		return err
	}
	pending, err := findSession(r.Context(), token, stagePending)
	if err != nil {
		return err
	}
	if err := twoFactorLimit.Check(r.Context(), "challenge|"+pending.user.ID, tooManyAttempts); err != nil {
		return err
	}
	signed, err := completeChallenge(r.Context(), g.App, pending, request.Code, g.Client(r))
	if err != nil {
		return err
	}
	return g.answer(w, r, signed)
}

func policyCovers(policy string, scope *access.Scope) bool {
	return policy == policyEveryone || policy == policyAdmins && scope.RoleKey == access.AdminRole
}

func findPolicy(ctx context.Context) (*policyAnswer, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	const missing = "(SELECT COUNT(*) FROM users u JOIN roles r ON r.id = u.role_id LEFT JOIN user_two_factor t ON t.user_id = u.id AND t.enabled_at IS NOT NULL " +
		"WHERE u.status = 'active' AND t.user_id IS NULL AND (o.two_factor_policy = 'everyone' OR o.two_factor_policy = 'admins' AND r.`key` = 'admin'))"
	found, err := database.First(ctx, db, func(row database.Row) (found policyAnswer, err error) {
		return found, row.Scan(&found.Policy, &found.Missing)
	}, "SELECT o.two_factor_policy, "+missing+" FROM organization_settings o WHERE o.id = 1")
	if err == nil && found == nil {
		found = &policyAnswer{Policy: policyNone}
	}
	return found, err
}

func updatePolicy(ctx context.Context, policy string) (*policyAnswer, error) {
	current, err := findPolicy(ctx)
	if err != nil || current.Policy == policy {
		return current, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if scope.Token == nil && policyCovers(policy, scope) {
		_, err := enabledFactor(ctx, scope.UserID)
		if fault.Is(err, CodeTwoFactorNotEnabled) {
			return nil, notEnabled("enable two-factor authentication on your account before requiring it")
		}
		if err != nil {
			return nil, err
		}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(tx *database.Tx) error {
		if _, err := database.Exec(ctx, tx, "UPDATE organization_settings SET two_factor_policy = ?, updated_at = ? WHERE id = 1", policy, clock.Now()); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record:  &change.Ref{Type: "organization", ID: organizationID},
			Type:    policyChanged,
			Payload: map[string]any{"old_policy": current.Policy, "new_policy": policy},
			Changes: []change.Field{{Field: "two_factor_policy", Old: current.Policy, New: policy}},
		})
	})
	if err != nil {
		return nil, err
	}
	return findPolicy(ctx)
}
