package identity

import (
	"cmp"
	"context"
	"log/slog"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/tenant"
)

const (
	loginSucceeded    = "login_succeeded"
	loginFailed       = "login_failed"
	loginLocked       = "login_locked"
	passwordChanged   = "password_changed"
	emailChanged      = "email_changed"
	sessionRevoked    = "session_revoked"
	twoFactorEnabled  = "two_factor_enabled"
	twoFactorDisabled = "two_factor_disabled"
	challengeFailed   = "two_factor_challenge_failed"
	recoveryCodeUsed  = "recovery_code_used"
	recoveryRenewed   = "recovery_codes_regenerated"

	PermissionChanged = "permission_changed"
	EmailChanged      = emailChanged

	newDeviceNotice = "new_device"

	noticeAttempts = 5

	lockoutFailures = 5
	lockoutWindow   = 15 * time.Minute

	CodeLoginLocked = "login_locked"

	longestSubject = 255
	longestIP      = 45
	longestAgent   = 255
)

var securityKinds = []string{
	loginSucceeded, loginFailed, loginLocked, twoFactorEnabled, twoFactorDisabled, challengeFailed, recoveryCodeUsed,
	recoveryRenewed, passwordChanged, sessionRevoked, tokenCreated, tokenRevoked, PermissionChanged, emailChanged,
}

type Client struct {
	IP    *string
	Agent *string
}

func (c Client) Address() string {
	if c.IP == nil {
		return known("")
	}
	return *c.IP
}

type SecurityEvent struct {
	UserID   *string
	Kind     string
	Subject  string
	Client   Client
	Metadata map[string]any
	NewEmail *EmailChange
}

func RecordSecurity(ctx context.Context, event SecurityEvent) {
	if err := recordSecurity(ctx, event); err != nil {
		slog.WarnContext(ctx, "could not record a security event", "kind", event.Kind, "error", err)
	}
}

func recordSecurity(ctx context.Context, event SecurityEvent) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	kind := event.notice()
	if event.Metadata == nil {
		event.Metadata = map[string]any{}
	}
	if event.Kind == loginSucceeded && event.UserID != nil {
		if kind, err = newDevice(ctx, db, &event); err != nil {
			slog.WarnContext(ctx, "could not check the login history of a device", "error", err)
		}
	}
	metadata, err := database.JSON(event.Metadata)
	if err != nil {
		return err
	}
	now := clock.Now()
	_, err = database.Exec(ctx, db,
		"INSERT INTO security_events (id, user_id, kind, subject, ip, user_agent, metadata, occurred_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		clock.NewID(), event.UserID, event.Kind, subjectOf(event.Subject), cut(event.Client.IP, longestIP), cut(event.Client.Agent, longestAgent), metadata, now)
	if err != nil || kind == "" || event.UserID == nil {
		return err
	}
	_, err = jobs.EnqueueNow(ctx, jobs.Job{
		Kind:        NoticeJob,
		Payload:     notice{kind, *event.UserID, event.Client.IP, event.Client.Agent, clock.Instant{Time: now}, event.NewEmail},
		MaxAttempts: noticeAttempts,
	})
	return err
}

func newDevice(ctx context.Context, db *database.DB, event *SecurityEvent) (string, error) {
	key := deviceKey(event.Client.Agent, event.Client.IP)
	event.Metadata["device_key"] = key
	history, err := database.First(ctx, db, func(row database.Row) (found [2]bool, err error) {
		return found, row.Scan(&found[0], &found[1])
	}, "SELECT EXISTS(SELECT 1 FROM security_events WHERE user_id = ? AND kind = ? AND JSON_EXTRACT(metadata, '$.device_key') IS NOT NULL), "+
		"EXISTS(SELECT 1 FROM security_events WHERE user_id = ? AND kind = ? AND JSON_UNQUOTE(JSON_EXTRACT(metadata, '$.device_key')) = ?)",
		*event.UserID, loginSucceeded, *event.UserID, loginSucceeded, key)
	if err != nil || !history[0] || history[1] {
		return "", err
	}
	return newDeviceNotice, nil
}

func subjectOf(subject string) *string {
	if subject == "" {
		return nil
	}
	return cut(&subject, longestSubject)
}

func cut(value *string, longest int) *string {
	if value == nil {
		return nil
	}
	characters := []rune(*value)
	shortened := string(characters[:min(len(characters), longest)])
	return &shortened
}

type attempt struct {
	email  string
	client Client
}

type failures struct {
	moments  []time.Time
	userID   *string
	lockedAt *time.Time
}

func (a attempt) ensureAllowed(ctx context.Context) error {
	now := clock.Now()
	recent, err := a.recentFailures(ctx, now.Add(-2*lockoutWindow))
	if err != nil {
		return err
	}
	until, locked := lockedUntil(recent.moments, now)
	if !locked {
		return nil
	}
	if recent.lockedAt == nil || recent.lockedAt.Before(recent.moments[0]) {
		RecordSecurity(ctx, SecurityEvent{
			UserID: recent.userID, Kind: loginLocked, Subject: a.email, Client: a.client,
			Metadata: map[string]any{"failures": len(recent.moments), "locked_until": until.Format(time.RFC3339Nano)},
		})
	}
	seconds := max(int64(until.Sub(now)/time.Second), 1)
	return fault.Newf(fault.RateLimited, CodeLoginLocked, "too many failed sign-in attempts; try again in %d minute(s)", (seconds+59)/60).
		WithDetails(map[string]any{"retry_after": seconds})
}

func lockedUntil(moments []time.Time, now time.Time) (time.Time, bool) {
	if len(moments) < lockoutFailures || moments[0].Sub(moments[lockoutFailures-1]) > lockoutWindow {
		return time.Time{}, false
	}
	until := moments[0].Add(lockoutWindow)
	return until, now.Before(until)
}

type pastLogin struct {
	kind   string
	userID *string
	moment time.Time
}

func (a attempt) recentFailures(ctx context.Context, since time.Time) (failures, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return failures{}, err
	}
	const latest = "SELECT kind, user_id, occurred_at FROM (SELECT kind, user_id, occurred_at FROM security_events " +
		"WHERE kind = ? AND subject = ? AND ip <=> ? AND occurred_at >= ? ORDER BY occurred_at DESC LIMIT ?) AS found"
	var arguments []any
	for _, wanted := range []struct {
		kind  string
		count int
	}{{loginSucceeded, 1}, {loginLocked, 1}, {loginFailed, lockoutFailures}} {
		arguments = append(arguments, wanted.kind, a.email, a.client.IP, since, wanted.count)
	}
	past, err := database.All(ctx, db, func(row database.Row) (found pastLogin, err error) {
		return found, row.Scan(&found.kind, &found.userID, &found.moment)
	}, latest+" UNION ALL "+latest+" UNION ALL "+latest+" ORDER BY occurred_at DESC", arguments...)
	return summarize(past), err
}

func summarize(past []pastLogin) failures {
	var found failures
	var signedIn bool
	for _, login := range past {
		switch login.kind {
		case loginSucceeded:
			signedIn = true
		case loginLocked:
			found.lockedAt = cmp.Or(found.lockedAt, &login.moment)
		case loginFailed:
			if !signedIn {
				found.moments = append(found.moments, login.moment)
				found.userID = cmp.Or(found.userID, login.userID)
			}
		}
	}
	return found
}
