package identity

import (
	"context"
	"net/http"
	"strings"
	"time"

	"aphel/access"
	"aphel/auth"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/limit"
	"aphel/tenant"
)

const (
	CodeSessionNotFound = "session_not_found"
	CodeCurrentSession  = "current_session_not_revocable"
)

var passwordLimit = limit.Limiter{Scope: "auth.password_change", Limit: 5, Window: 15 * time.Minute}

type deviceAnswer struct {
	Browser *string `json:"browser"`
	System  *string `json:"os"`
	Kind    string  `json:"kind"`
}

func describeAgent(agent *string) deviceAnswer {
	optional := func(name string) *string {
		if name == "" {
			return nil
		}
		return &name
	}
	device := DescribeDevice(agent)
	return deviceAnswer{optional(device.Browser), optional(device.System), device.Kind}
}

type activeSession struct {
	ID       string       `json:"id"`
	Current  bool         `json:"current"`
	Device   deviceAnswer `json:"device"`
	Agent    *string      `json:"user_agent"`
	IP       *string      `json:"ip"`
	Created  clock.Moment `json:"created_at"`
	LastSeen clock.Moment `json:"last_seen_at"`
	Expires  clock.Moment `json:"expires_at"`
}

type ChangePasswordRequest struct {
	Current string `json:"current_password"`
	New     string `json:"new_password"`
}

type revokedAnswer struct {
	Revoked int64 `json:"revoked"`
}

type passwordAnswer struct {
	Revoked int64 `json:"revoked_sessions"`
}

func (g *Gate) mountSecurity(routes *httpapi.Group) {
	routes.Open(http.MethodGet, "/security/sessions", g.withSession(func(w http.ResponseWriter, r *http.Request, session *Session) error {
		return httpapi.Respond(w, http.StatusOK)(listSessions(r.Context(), session))
	}))
	routes.Open(http.MethodDelete, "/security/sessions/{session_id}", g.withSession(func(w http.ResponseWriter, r *http.Request, session *Session) error {
		return httpapi.Done(w, revokeSession(r.Context(), session, r.PathValue("session_id"), g.Client(r)))
	}))
	routes.Open(http.MethodPost, "/security/sessions/revoke-others", g.withSession(func(w http.ResponseWriter, r *http.Request, session *Session) error {
		return httpapi.Respond(w, http.StatusOK)(revokeOthers(r.Context(), session, g.Client(r)))
	}))
	routes.Open(http.MethodPost, "/security/password", g.withSession(func(w http.ResponseWriter, r *http.Request, session *Session) error {
		request, err := httpapi.Body[ChangePasswordRequest](w, r)
		if err != nil {
			return err
		}
		if err := passwordLimit.Check(r.Context(), "password:"+session.User.ID, tooManyAttempts); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(changePassword(r.Context(), session, request, g.Client(r)))
	}))
	routes.Open(http.MethodGet, "/security/events", g.withSession(func(w http.ResponseWriter, r *http.Request, session *Session) error {
		return answerEvents(w, r, func() (*string, error) { return &session.User.ID, nil })
	}))
	routes.Open(http.MethodGet, "/security/events/organization", g.withSession(func(w http.ResponseWriter, r *http.Request, session *Session) error {
		return answerEvents(w, r, func() (*string, error) { return nil, session.Scope.Require(access.UsersManage) })
	}))
}

func sessionsOf(ctx context.Context, userID, rest string, arguments ...any) ([]activeSession, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found activeSession, err error) {
		err = row.Scan(&found.ID, &found.IP, &found.Agent, &found.Created, &found.LastSeen, &found.Expires)
		found.Device = describeAgent(found.Agent)
		return found, err
	}, "SELECT id, ip, user_agent, created_at, last_seen_at, expires_at FROM sessions WHERE user_id = ? AND stage = ? AND revoked_at IS NULL AND expires_at > ? "+rest,
		append([]any{userID, stageFull, clock.Now()}, arguments...)...)
}

func listSessions(ctx context.Context, session *Session) ([]activeSession, error) {
	found, err := sessionsOf(ctx, session.User.ID, "ORDER BY id = ? DESC, last_seen_at DESC, id DESC", session.ID)
	for index := range found {
		found[index].Current = found[index].ID == session.ID
	}
	return append([]activeSession{}, found...), err
}

func revokeSession(ctx context.Context, session *Session, id string, client Client) error {
	found, err := sessionsOf(ctx, session.User.ID, "AND id = ?", strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return sessionNotFound()
	}
	ended := found[0]
	if ended.ID == session.ID {
		return fault.New(fault.Validation, CodeCurrentSession, "the current session is ended by signing out")
	}
	count, err := revoke(ctx, Revocation{SessionID: ended.ID})
	if err != nil {
		return err
	}
	if count == 0 {
		return sessionNotFound()
	}
	RecordSecurity(ctx, SecurityEvent{UserID: &session.User.ID, Kind: sessionRevoked, Client: client, Metadata: map[string]any{
		"scope": "single", "session_id": ended.ID, "session_ip": ended.IP, "session_device": DescribeDevice(ended.Agent).Label(),
	}})
	return nil
}

func sessionNotFound() error {
	return fault.New(fault.NotFound, CodeSessionNotFound, "session not found")
}

func revokeOthers(ctx context.Context, session *Session, client Client) (*revokedAnswer, error) {
	count, err := revoke(ctx, Revocation{UserID: session.User.ID, Keep: session.ID})
	if err != nil {
		return nil, err
	}
	if count > 0 {
		RecordSecurity(ctx, SecurityEvent{UserID: &session.User.ID, Kind: sessionRevoked, Client: client, Metadata: map[string]any{"scope": "others", "count": count}})
	}
	return &revokedAnswer{count}, nil
}

func changePassword(ctx context.Context, session *Session, request ChangePasswordRequest, client Client) (*passwordAnswer, error) {
	var problems fault.Problems
	if request.Current == "" {
		problems.Check("current_password", "is required")
	}
	if problem := passwordProblem(request.New); problem != "" {
		problems.Check("new_password", problem)
	} else if request.New == request.Current {
		problems.Check("new_password", "must be different from the current password")
	}
	if err := problems.Failure("invalid password"); err != nil {
		return nil, err
	}
	matches, err := passwordMatches(ctx, session.User.ID, request.Current)
	if err != nil {
		return nil, err
	}
	if !matches {
		const problem = "the current password is not correct"
		refused := fault.Field(problem, "current_password", problem)
		refused.Code = CodeInvalidPassword
		return nil, refused
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	hash, answer := auth.HashPassword(request.New), &passwordAnswer{}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := database.Exec(ctx, tx, "UPDATE users SET password_hash = ? WHERE id = ?", hash, session.User.ID); err != nil {
			return err
		}
		answer.Revoked, err = Revocation{UserID: session.User.ID, Keep: session.ID}.Apply(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	RecordSecurity(ctx, SecurityEvent{UserID: &session.User.ID, Kind: passwordChanged, Client: client, Metadata: map[string]any{"source": "account", "revoked_sessions": answer.Revoked}})
	return answer, nil
}
