package identity

import (
	"context"
	"time"

	"aphel/auth"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/mail"
	"aphel/organization"
	"aphel/tenant"
)

const CodeInvalidLink = "invalid_token"

type linkKind struct {
	purpose  string
	path     string
	lifetime time.Duration
}

var (
	verification  = linkKind{"email_verification", verifyPath, 48 * time.Hour}
	passwordReset = linkKind{"password_reset", resetPath, time.Hour}
	invitation    = linkKind{"invitation", acceptPath, 7 * 24 * time.Hour}
)

func (k linkKind) replace(ctx context.Context, q database.Querier, userID string) (string, error) {
	if err := k.cancel(ctx, q, userID); err != nil {
		return "", err
	}
	return k.issue(ctx, q, userID)
}

func (k linkKind) cancel(ctx context.Context, q database.Querier, userID string) error {
	_, err := database.Exec(ctx, q, "UPDATE user_tokens SET used_at = ? WHERE user_id = ? AND purpose = ? AND used_at IS NULL", clock.Now(), userID, k.purpose)
	return err
}

func (k linkKind) issue(ctx context.Context, q database.Querier, userID string) (string, error) {
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return "", err
	}
	token, digest := auth.IssueToken()
	_, err = database.Exec(ctx, q, "INSERT INTO user_tokens (id, user_id, purpose, token_hash, payload, expires_at) VALUES (?, ?, ?, ?, NULL, ?)",
		clock.NewID(), userID, k.purpose, digest, clock.Now().Add(k.lifetime))
	return settings.AppLink(k.path) + "?token=" + token, err
}

func (k linkKind) find(ctx context.Context, token string) (*account, error) {
	found, err := findAccount(ctx, "JOIN user_tokens t ON t.user_id = u.id WHERE t.token_hash = ? AND t.purpose = ? AND t.used_at IS NULL AND t.expires_at > ?",
		auth.TokenDigest(token), k.purpose, clock.Now())
	if err == nil && found == nil {
		err = invalidLink()
	}
	return found, err
}

func (k linkKind) consume(ctx context.Context, q database.Querier, token string) error {
	now := clock.Now()
	used, err := database.Exec(ctx, q, "UPDATE user_tokens SET used_at = ? WHERE token_hash = ? AND purpose = ? AND used_at IS NULL AND expires_at > ?",
		now, auth.TokenDigest(token), k.purpose, now)
	if err == nil && used != 1 {
		err = invalidLink()
	}
	return err
}

func invalidLink() error {
	return fault.New(fault.Validation, CodeInvalidLink, "the link is invalid or has expired")
}

type letterOf func(to User, link string, locale mail.Locale) mail.Letter

func (k linkKind) send(ctx context.Context, user User, compose letterOf) (mail.Delivery, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return mail.Delivery{}, err
	}
	link, err := k.replace(ctx, db, user.ID)
	if err != nil {
		return mail.Delivery{}, err
	}
	locale := mail.LocaleOf(user.Locale)
	message, err := mail.Write(ctx, user.Email, locale, compose(user, link, locale))
	if err != nil {
		return mail.Delivery{}, err
	}
	return mail.Offer(ctx, message, link), nil
}

func sendVerification(ctx context.Context, user User) (mail.Delivery, error) {
	if !user.Active() || user.Verified != nil {
		return mail.Delivery{}, nil
	}
	return verification.send(ctx, user, verificationLetter)
}

func sendPasswordReset(ctx context.Context, user User) (mail.Delivery, error) {
	if !user.Active() {
		return mail.Delivery{}, nil
	}
	return passwordReset.send(ctx, user, resetLetter)
}

func SendVerification(ctx context.Context, userID string) (mail.Delivery, error) {
	return sendTo(ctx, userID, sendVerification)
}

func SendPasswordReset(ctx context.Context, userID string) (mail.Delivery, error) {
	return sendTo(ctx, userID, sendPasswordReset)
}

func sendTo(ctx context.Context, userID string, send func(context.Context, User) (mail.Delivery, error)) (mail.Delivery, error) {
	user, err := findUser(ctx, userID)
	if err != nil || user == nil {
		return mail.Delivery{}, err
	}
	return send(ctx, *user)
}

func findUser(ctx context.Context, id string) (*User, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found User, err error) {
		return found, row.Scan(found.targets()...)
	}, "SELECT "+userColumns+" FROM users u WHERE u.id = ?", id)
}

func IssueInvitation(ctx context.Context, tx *database.Tx, userID string) (string, error) {
	return invitation.issue(ctx, tx, userID)
}

func ReplaceInvitation(ctx context.Context, tx *database.Tx, userID string) (string, error) {
	return invitation.replace(ctx, tx, userID)
}

func CancelInvitation(ctx context.Context, tx *database.Tx, userID string) error {
	return invitation.cancel(ctx, tx, userID)
}

type invitationContext struct {
	inviter            string
	organization       string
	organizationLocale string
	inviteeLocale      *string
}

func SendInvitation(ctx context.Context, inviterID, email, link string) (mail.Delivery, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return mail.Delivery{}, err
	}
	known, err := database.First(ctx, db, func(row database.Row) (found invitationContext, err error) {
		return found, row.Scan(&found.organization, &found.organizationLocale, &found.inviter, &found.inviteeLocale)
	}, "SELECT o.name, o.locale, u.display_name, (SELECT invitee.locale FROM users invitee WHERE invitee.email = ?) "+
		"FROM organization_settings o JOIN users u ON u.id = ? WHERE o.id = 1", email, inviterID)
	if err != nil {
		return mail.Delivery{}, err
	}
	if known == nil {
		return mail.Delivery{}, fault.New(fault.NotFound, "", "organization was not found")
	}
	locale := mail.LocaleOf(known.inviteeLocale, &known.organizationLocale)
	message, err := mail.Write(ctx, email, locale, invitationLetter(known.inviter, known.organization, link, locale))
	if err != nil {
		return mail.Delivery{}, err
	}
	return mail.Offer(ctx, message, link), nil
}
