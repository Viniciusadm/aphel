package console

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"aphel/auth"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
)

const (
	shortestPassword = 8
	longestPassword  = 128
	longestName      = 140
	longestEmail     = 255

	lockoutAttempts    = 5
	lockoutTime        = 15 * time.Minute
	sessionLifetime    = 12 * time.Hour
	invitationLifetime = 7 * 24 * time.Hour
	seenRefresh        = time.Minute

	statusInvited = "invited"
	statusActive  = "active"
)

var unknownHash = sync.OnceValue(func() string { return auth.HashPassword("") })

func tidyEmail(written string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(written))
	name, domain, _ := strings.Cut(email, "@")
	if len(email) > longestEmail || name == "" || !strings.Contains(domain, ".") {
		return "", fault.New(fault.Validation, "operator_email_invalid", "the email is not valid")
	}
	return email, nil
}

func tidyIdentity(email, name string) (string, string, error) {
	email, err := tidyEmail(email)
	if err != nil {
		return "", "", err
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > longestName {
		return "", "", fault.Newf(fault.Validation, "operator_name_invalid", "the name must have 1 to %d characters", longestName)
	}
	return email, name, nil
}

func checkPassword(password string) error {
	if size := utf8.RuneCountInString(password); size < shortestPassword || size > longestPassword {
		return fault.Newf(fault.Validation, "operator_password_invalid", "the password must have %d to %d characters", shortestPassword, longestPassword)
	}
	return nil
}

func CreateOperator(ctx context.Context, db *database.DB, email, name, password string) (*Operator, error) {
	email, name, err := tidyIdentity(email, name)
	if err != nil {
		return nil, err
	}
	if err := checkPassword(password); err != nil {
		return nil, err
	}
	return operators{db}.insert(ctx, email, name, statusActive, auth.HashPassword(password), nil, nil)
}

func (o operators) authenticate(ctx context.Context, email, password string) (*Operator, error) {
	refused := fault.New(fault.Unauthorized, "console_invalid_credentials", "the email or the password is wrong")
	known, err := o.credentials(ctx, strings.ToLower(strings.TrimSpace(email)))
	if err != nil {
		return nil, err
	}
	if known == nil {
		auth.VerifyPassword(password, unknownHash())
		return nil, refused
	}
	now := clock.Now()
	if known.lockedUntil != nil && known.lockedUntil.After(now) {
		return nil, fault.New(fault.RateLimited, "console_sign_in_locked", "too many wrong passwords; try again in a few minutes")
	}
	operator := &known.operator
	if !auth.VerifyPassword(password, known.hash) || operator.Status != statusActive {
		failures, locked := known.failures+1, (*time.Time)(nil)
		if failures >= lockoutAttempts {
			until := now.Add(lockoutTime)
			failures, locked = 0, &until
		}
		if _, err := o.update(ctx, operator.ID, "failed_logins = ?, locked_until = ? WHERE id = ?", failures, locked); err != nil {
			return nil, err
		}
		return nil, refused
	}
	operator.LastLoginAt = &clock.Moment{Time: now}
	_, err = o.update(ctx, operator.ID, "failed_logins = 0, locked_until = NULL, last_login_at = ? WHERE id = ?", now)
	return operator, err
}

func (o operators) open(ctx context.Context, operatorID string, ip, agent *string) (token string, err error) {
	token, digest := auth.IssueToken()
	_, err = database.Exec(ctx, o.db,
		"INSERT INTO operator_sessions (id, operator_id, token_hash, ip, user_agent, expires_at) VALUES (?, ?, ?, ?, LEFT(?, 255), ?)",
		clock.NewID(), operatorID, digest, ip, agent, clock.Now().Add(sessionLifetime))
	return token, err
}

func (o operators) session(ctx context.Context, token string) (*session, error) {
	found, err := o.live(ctx, auth.TokenDigest(token))
	if err != nil || found == nil {
		return nil, err
	}
	if clock.Now().Sub(found.seenAt) > seenRefresh {
		err = o.touch(ctx, found.id)
	}
	return found, err
}

func (o operators) changePassword(ctx context.Context, signed *session, current, next string) error {
	if err := checkPassword(next); err != nil {
		return err
	}
	hash, err := database.First(ctx, o.db, database.Value[string], "SELECT password_hash FROM operators WHERE id = ?", signed.operator.ID)
	if err != nil {
		return err
	}
	if hash == nil || !auth.VerifyPassword(current, *hash) {
		return fault.New(fault.Validation, "operator_password_wrong", "the current password is wrong")
	}
	if _, err := o.update(ctx, signed.operator.ID, "password_hash = ? WHERE id = ?", auth.HashPassword(next)); err != nil {
		return err
	}
	return o.revokeAll(ctx, signed.operator.ID, signed.id)
}

func (o operators) invite(ctx context.Context, email, name string) (*Operator, string, error) {
	email, name, err := tidyIdentity(email, name)
	if err != nil {
		return nil, "", err
	}
	token, digest := auth.IssueToken()
	expires := clock.Now().Add(invitationLifetime)
	invited, err := o.insert(ctx, email, name, statusInvited, "", &digest, &expires)
	return invited, token, err
}

func (o operators) renew(ctx context.Context, id string) (*Operator, string, error) {
	token, digest := auth.IssueToken()
	renewed, err := o.update(ctx, id, "invite_token_hash = ?, invite_expires_at = ? WHERE id = ? AND status = 'invited'",
		digest, clock.Now().Add(invitationLifetime))
	if err != nil {
		return nil, "", err
	}
	if !renewed {
		return nil, "", fault.New(fault.Conflict, "operator_not_invited", "only invited operators get a new invitation link")
	}
	invited, err := o.find(ctx, id)
	return invited, token, err
}

func (o operators) accept(ctx context.Context, token, password string) (*Operator, error) {
	if err := checkPassword(password); err != nil {
		return nil, err
	}
	invited, err := o.invited(ctx, auth.TokenDigest(token))
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	accepted, err := o.update(ctx, invited.ID, "password_hash = ?, status = 'active', invite_token_hash = NULL,"+
		" invite_expires_at = NULL, last_login_at = ? WHERE id = ? AND status = 'invited'", auth.HashPassword(password), now)
	if err == nil && !accepted {
		err = noOperator()
	}
	invited.Status, invited.LastLoginAt = statusActive, &clock.Moment{Time: now}
	return invited, err
}

func (o operators) deactivate(ctx context.Context, actor *Operator, id string) (*Operator, error) {
	if actor.ID == id {
		return nil, fault.New(fault.Conflict, "operator_self_deactivation", "you cannot deactivate yourself")
	}
	changed, err := o.update(ctx, id, "status = 'deactivated', invite_token_hash = NULL, invite_expires_at = NULL"+
		" WHERE id = ? AND status <> 'deactivated'")
	if err == nil && !changed {
		err = noOperator()
	}
	if err != nil {
		return nil, err
	}
	if err := o.revokeAll(ctx, id, ""); err != nil {
		return nil, err
	}
	return o.find(ctx, id)
}
