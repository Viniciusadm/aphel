package identity

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/auth"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/limit"
	"aphel/module"
	"aphel/organization"
	"aphel/tenant"
)

const (
	shortestPassword = 8
	longestPassword  = 128
	longestName      = 140

	statusInvited = "invited"
)

var resetLimit = limit.Limiter{Scope: "auth.password_reset", Limit: 5, Window: 15 * time.Minute}

type TokenRequest struct {
	Token string `json:"token"`
}

type ForgotPasswordRequest struct {
	Email string `json:"email"`
}

type ResetPasswordRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

type AcceptInvitationRequest struct {
	Token    string  `json:"token"`
	Name     *string `json:"display_name"`
	Password string  `json:"password"`
}

type invitationPreview struct {
	Organization    string `json:"organization_name"`
	Email           string `json:"email"`
	RequiresAccount bool   `json:"requires_account"`
}

func (g *Gate) mountAccounts(routes *httpapi.Group) {
	routes.Open(http.MethodPost, "/auth/verify-email", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[TokenRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Done(w, verifyEmail(r.Context(), request.Token))
	})
	routes.Open(http.MethodPost, "/auth/resend-verification", g.resendVerification)
	routes.Open(http.MethodPost, "/auth/forgot-password", g.forgotPassword)
	routes.Open(http.MethodPost, "/auth/reset-password", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[ResetPasswordRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Done(w, resetPassword(r.Context(), request, g.Client(r)))
	})
	routes.Open(http.MethodPost, "/auth/invitation", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[TokenRequest](w, r)
		if err != nil {
			return err
		}
		preview, err := previewInvitation(r.Context(), request.Token)
		if err != nil {
			return err
		}
		return httpapi.JSON(w, http.StatusOK, preview)
	})
	routes.Open(http.MethodPost, "/auth/accept-invitation", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[AcceptInvitationRequest](w, r)
		if err != nil {
			return err
		}
		signed, err := acceptInvitation(r.Context(), g.App, request, g.Client(r))
		if err != nil {
			return err
		}
		return g.answer(w, r, signed)
	})
}

func (g *Gate) resendVerification(w http.ResponseWriter, r *http.Request) error {
	session, err := g.Session(r)
	if err != nil {
		return err
	}
	if err := resetLimit.Check(r.Context(), "verification|"+session.User.ID, tooManyAttempts); err != nil {
		return err
	}
	_, err = sendVerification(r.Context(), session.User)
	return httpapi.Done(w, err)
}

func (g *Gate) forgotPassword(w http.ResponseWriter, r *http.Request) error {
	request, err := httpapi.Body[ForgotPasswordRequest](w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := resetLimit.Check(ctx, "forgot|"+g.Client(r).address(), tooManyAttempts); err != nil {
		return err
	}
	found, err := findAccount(ctx, "WHERE u.email = ?", tidyEmail(request.Email))
	if err != nil {
		return err
	}
	if found != nil {
		if _, err := sendPasswordReset(ctx, found.user); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func passwordProblem(password string) string {
	if length := utf8.RuneCountInString(password); length >= shortestPassword && length <= longestPassword {
		return ""
	}
	return fmt.Sprintf("must be between %d and %d characters", shortestPassword, longestPassword)
}

func verifyEmail(ctx context.Context, token string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	now := clock.Now()
	verified, err := database.Exec(ctx, db, "UPDATE user_tokens t JOIN users u ON u.id = t.user_id SET t.used_at = ?, u.email_verified_at = COALESCE(u.email_verified_at, ?) "+
		"WHERE t.token_hash = ? AND t.purpose = ? AND t.used_at IS NULL AND t.expires_at > ?", now, now, auth.TokenDigest(token), verification.purpose, now)
	if err == nil && verified == 0 {
		err = invalidLink()
	}
	return err
}

func consumeLink(ctx context.Context, kind linkKind, token string, write func(*database.Tx, time.Time) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(tx *database.Tx) error {
		if err := kind.consume(ctx, tx, token); err != nil {
			return err
		}
		return write(tx, clock.Now())
	})
}

func resetPassword(ctx context.Context, request ResetPasswordRequest, client Client) error {
	if problem := passwordProblem(request.Password); problem != "" {
		return fault.Field("invalid password", "password", problem)
	}
	found, err := passwordReset.find(ctx, request.Token)
	if err != nil {
		return err
	}
	hash := auth.HashPassword(request.Password)
	err = consumeLink(ctx, passwordReset, request.Token, func(tx *database.Tx, now time.Time) error {
		_, err := database.Exec(ctx, tx, "UPDATE users SET password_hash = ?, email_verified_at = COALESCE(email_verified_at, ?) WHERE id = ?", hash, now, found.user.ID)
		if err != nil {
			return err
		}
		_, err = Revocation{UserID: found.user.ID}.Apply(ctx, tx)
		return err
	})
	if err != nil {
		return err
	}
	RecordSecurity(ctx, SecurityEvent{UserID: &found.user.ID, Kind: passwordChanged, Client: client})
	return nil
}

func pendingInvitation(ctx context.Context, token string) (*account, error) {
	found, err := invitation.find(ctx, token)
	if err == nil && found.user.Status != statusInvited {
		return nil, invalidLink()
	}
	return found, err
}

func previewInvitation(ctx context.Context, token string) (*invitationPreview, error) {
	found, err := pendingInvitation(ctx, token)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		return nil, invalidLink()
	}
	return &invitationPreview{profile.Name, found.user.Email, !found.hasPassword()}, nil
}

func acceptInvitation(ctx context.Context, app *module.App, request AcceptInvitationRequest, client Client) (*SignedIn, error) {
	found, err := pendingInvitation(ctx, request.Token)
	if err != nil {
		return nil, err
	}
	if found.hasPassword() {
		if !auth.VerifyPassword(request.Password, *found.password) {
			return nil, invalidCredentials()
		}
	} else if err := found.complete(request); err != nil {
		return nil, err
	}
	err = consumeLink(ctx, invitation, request.Token, func(tx *database.Tx, now time.Time) error {
		if found.user.Verified == nil {
			found.user.Verified = &now
		}
		_, err := database.Exec(ctx, tx, "UPDATE users SET display_name = ?, password_hash = ?, email_verified_at = ?, joined_at = COALESCE(joined_at, ?), status = ? WHERE id = ? AND status = ?",
			found.user.DisplayName, *found.password, *found.user.Verified, now, statusActive, found.user.ID, statusInvited)
		return err
	})
	if err != nil {
		return nil, err
	}
	found.user.Status = statusActive
	return signIn(ctx, app, found, client)
}

func (a *account) hasPassword() bool { return a.password != nil && *a.password != "" }

func (a *account) complete(request AcceptInvitationRequest) error {
	var problems fault.Problems
	name := ""
	if request.Name != nil {
		name = strings.TrimSpace(*request.Name)
	}
	if name == "" || utf8.RuneCountInString(name) > longestName {
		problems.Check("display_name", fmt.Sprintf("must have between 1 and %d characters", longestName))
	}
	problems.Check("password", passwordProblem(request.Password))
	if err := problems.Failure("invalid account data"); err != nil {
		return err
	}
	hash := auth.HashPassword(request.Password)
	a.user.DisplayName, a.password = name, &hash
	return nil
}

func invalidCredentials() error { return fault.New(fault.Unauthorized, "", "invalid credentials") }

func tidyEmail(written string) string { return lowerASCII(strings.TrimSpace(written)) }

func ParseEmail(written string) (string, bool) {
	email := tidyEmail(written)
	return email, strings.Contains(email, "@") && !strings.HasPrefix(email, "@") && !strings.HasSuffix(email, "@")
}
