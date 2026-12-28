package identity

import (
	"context"
	"strings"
	"time"

	"aphel/auth"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/organization"
	"aphel/secrets"
	"aphel/tenant"
)

const (
	CodeTwoFactorEnabled     = "two_factor_already_enabled"
	CodeTwoFactorNotEnabled  = "two_factor_not_enabled"
	CodeTwoFactorNotStarted  = "two_factor_setup_not_started"
	CodeInvalidTwoFactor     = "invalid_two_factor_code"
	CodeInvalidPassword      = "invalid_current_password"
	CodeTwoFactorExceeded    = "two_factor_attempts_exceeded"
	mostChallengeAttempts    = 5
	invalidTwoFactorCodeWhy  = "invalid_two_factor_code"
	factorTotp, factorBackup = "totp", "recovery_code"
)

type factor struct {
	userID   string
	secret   string
	enabled  *time.Time
	lastStep *int64
}

type factorStatus struct {
	Enabled   bool          `json:"enabled"`
	Pending   bool          `json:"pending_setup"`
	EnabledAt *clock.Moment `json:"enabled_at"`
	Remaining int           `json:"recovery_codes_remaining"`
}

type factorSetup struct {
	Secret string `json:"secret"`
	URI    string `json:"otpauth_uri"`
	Image  string `json:"qr_code_svg"`
}

type recoveryAnswer struct {
	Codes []string `json:"recovery_codes"`
}

func secretContext(userID string) string { return "aphel:two_factor:" + userID + ":totp" }

func findFactor(ctx context.Context, userID string) (*factor, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var sealed secrets.Sealed
	found, err := database.First(ctx, db, func(row database.Row) (factor, error) {
		found := factor{userID: userID}
		return found, row.Scan(append(sealed.Targets(), &found.enabled, &found.lastStep)...)
	}, "SELECT key_id, nonce, ciphertext, enabled_at, last_used_step FROM user_two_factor WHERE user_id = ?", userID)
	if err != nil || found == nil {
		return nil, err
	}
	found.secret, err = secrets.DecryptText(sealed, secretContext(userID))
	return found, err
}

func enabledFactor(ctx context.Context, userID string) (*factor, error) {
	found, err := findFactor(ctx, userID)
	if err == nil && (found == nil || found.enabled == nil) {
		return nil, notEnabled("two-factor authentication is not enabled")
	}
	return found, err
}

func twoFactorStatus(ctx context.Context, userID string) (*factorStatus, error) {
	found, err := findFactor(ctx, userID)
	if err != nil || found == nil {
		return &factorStatus{}, err
	}
	if found.enabled == nil {
		return &factorStatus{Pending: true}, nil
	}
	remaining, err := remainingCodes(ctx, userID)
	return &factorStatus{Enabled: true, EnabledAt: &clock.Moment{Time: *found.enabled}, Remaining: remaining}, err
}

func beginSetup(ctx context.Context, session *Session) (*factorSetup, error) {
	user := session.User
	if session.TwoFactor.Enabled {
		return nil, alreadyEnabled()
	}
	secret := newTotpSecret()
	sealed, err := secrets.EncryptText(secret, secretContext(user.ID))
	if err != nil {
		return nil, err
	}
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := database.Exec(ctx, tx, "DELETE FROM user_two_factor WHERE user_id = ? AND enabled_at IS NULL", user.ID); err != nil {
			return err
		}
		now := clock.Now()
		created, err := database.Exec(ctx, tx, "INSERT IGNORE INTO user_two_factor (user_id, key_id, nonce, ciphertext, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
			user.ID, sealed.KeyID, sealed.Nonce, sealed.Ciphertext, now, now)
		if err == nil && created != 1 {
			return alreadyEnabled()
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	uri := provisioningURI(secret, user.Email, settings.Profile.ProductName())
	image, err := qrCode(uri)
	return &factorSetup{secret, uri, image}, err
}

func confirmSetup(ctx context.Context, userID, code string, client Client) (*recoveryAnswer, error) {
	found, err := findFactor(ctx, userID)
	switch {
	case err != nil:
		return nil, err
	case found == nil:
		return nil, fault.New(fault.Conflict, CodeTwoFactorNotStarted, "start the two-factor setup before confirming it")
	case found.enabled != nil:
		return nil, alreadyEnabled()
	}
	now := clock.Now()
	step, matched := matchingStep(found.secret, compactCode(code), now)
	if !matched {
		return nil, invalidCode()
	}
	codes, err := renewCodes(ctx, userID, func(ctx context.Context, tx *database.Tx) error {
		updated, err := database.Exec(ctx, tx, "UPDATE user_two_factor SET enabled_at = ?, last_used_step = ?, updated_at = ? WHERE user_id = ? AND enabled_at IS NULL", now, step, now, userID)
		if err == nil && updated != 1 {
			return alreadyEnabled()
		}
		return err
	})
	if err == nil {
		RecordSecurity(ctx, SecurityEvent{UserID: &userID, Kind: twoFactorEnabled, Client: client})
	}
	return codes, err
}

func renewCodes(ctx context.Context, userID string, before func(context.Context, *database.Tx) error) (*recoveryAnswer, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	codes, now := make([]string, recoveryCodes), clock.Now()
	statement := database.NewStatement("INSERT INTO two_factor_recovery_codes (id, user_id, code_hash, created_at) VALUES ")
	for index := range codes {
		codes[index] = newRecoveryCode()
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?, ?, ?)", clock.NewID(), userID, auth.TokenDigest(compactCode(codes[index])), now)
	}
	return &recoveryAnswer{codes}, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := before(ctx, tx); err != nil {
			return err
		}
		if _, err := database.Exec(ctx, tx, "DELETE FROM two_factor_recovery_codes WHERE user_id = ?", userID); err != nil {
			return err
		}
		_, err := database.Run(ctx, tx, statement)
		return err
	})
}

func disableTwoFactor(ctx context.Context, userID string, request DisableTwoFactorRequest, client Client) error {
	found, err := enabledFactor(ctx, userID)
	if err != nil {
		return err
	}
	if err := confirmPassword(ctx, userID, request.Password); err != nil {
		return err
	}
	used, err := found.verify(ctx, request.Code, client)
	if err != nil {
		return err
	}
	if used == "" {
		return invalidCode()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for _, table := range []string{"two_factor_recovery_codes", "user_two_factor"} {
			if _, err := database.Exec(ctx, tx, "DELETE FROM "+table+" WHERE user_id = ?", userID); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		RecordSecurity(ctx, SecurityEvent{UserID: &userID, Kind: twoFactorDisabled, Client: client, Metadata: map[string]any{"factor": used}})
	}
	return err
}

func regenerateCodes(ctx context.Context, userID string, request RegenerateRecoveryCodesRequest, client Client) (*recoveryAnswer, error) {
	found, err := enabledFactor(ctx, userID)
	if err != nil {
		return nil, err
	}
	switch {
	case request.Password != nil && *request.Password != "":
		err = confirmPassword(ctx, userID, *request.Password)
	case request.Code != nil && strings.TrimSpace(*request.Code) != "":
		var used string
		if used, err = found.verify(ctx, *request.Code, client); err == nil && used == "" {
			err = invalidCode()
		}
	default:
		const problem = "password or code is required"
		err = fault.Fields("confirm with your password or a two-factor code", fault.Violation{Field: "password", Message: problem}, fault.Violation{Field: "code", Message: problem})
	}
	if err != nil {
		return nil, err
	}
	codes, err := renewCodes(ctx, userID, func(context.Context, *database.Tx) error { return nil })
	if err == nil {
		RecordSecurity(ctx, SecurityEvent{UserID: &userID, Kind: recoveryRenewed, Client: client})
	}
	return codes, err
}

func (f *factor) verify(ctx context.Context, code string, client Client) (used string, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	code = compactCode(code)
	if isTotp(code) {
		step, matched := matchingStep(f.secret, code, clock.Now())
		if !matched || f.lastStep != nil && *f.lastStep >= step {
			return "", nil
		}
		claimed, err := database.Exec(ctx, db, "UPDATE user_two_factor SET last_used_step = ? WHERE user_id = ? AND enabled_at IS NOT NULL AND (last_used_step IS NULL OR last_used_step < ?)", step, f.userID, step)
		if err != nil || claimed != 1 {
			return "", err
		}
		return factorTotp, nil
	}
	if code = lowerASCII(code); !isRecovery(code) {
		return "", nil
	}
	consumed, err := database.Exec(ctx, db, "UPDATE two_factor_recovery_codes SET used_at = ? WHERE user_id = ? AND code_hash = ? AND used_at IS NULL", clock.Now(), f.userID, auth.TokenDigest(code))
	if err != nil || consumed != 1 {
		return "", err
	}
	remaining, err := remainingCodes(ctx, f.userID)
	if err != nil {
		return "", err
	}
	RecordSecurity(ctx, SecurityEvent{UserID: &f.userID, Kind: recoveryCodeUsed, Client: client, Metadata: map[string]any{"remaining": remaining}})
	return factorBackup, nil
}

func remainingCodes(ctx context.Context, userID string) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	count, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM two_factor_recovery_codes WHERE user_id = ? AND used_at IS NULL", userID)
	if err != nil {
		return 0, err
	}
	return *count, nil
}

func confirmPassword(ctx context.Context, userID, password string) error {
	matches, err := passwordMatches(ctx, userID, password)
	if err == nil && !matches {
		return fault.New(fault.Validation, CodeInvalidPassword, "the password is incorrect")
	}
	return err
}

func passwordMatches(ctx context.Context, userID, password string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	stored, err := database.First(ctx, db, database.Value[*string], "SELECT password_hash FROM users WHERE id = ?", userID)
	if err != nil {
		return false, err
	}
	return stored != nil && *stored != nil && auth.VerifyPassword(password, **stored), nil
}

func alreadyEnabled() error {
	return fault.New(fault.Conflict, CodeTwoFactorEnabled, "two-factor authentication is already enabled")
}

func notEnabled(message string) error {
	return fault.New(fault.Conflict, CodeTwoFactorNotEnabled, message)
}

func invalidCode() error {
	return fault.New(fault.Validation, CodeInvalidTwoFactor, "the two-factor code is invalid or was already used")
}
