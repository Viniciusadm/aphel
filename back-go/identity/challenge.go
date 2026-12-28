package identity

import (
	"context"

	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/tenant"
)

func completeChallenge(ctx context.Context, app *module.App, pending *storedSession, code string, client Client) (*SignedIn, error) {
	try := attempt{lowerASCII(pending.user.Email), client}
	if err := try.ensureAllowed(ctx); err != nil {
		return nil, err
	}
	verified, err := verifyChallenge(ctx, pending.user.ID, code, client)
	if err != nil {
		return nil, err
	}
	if !verified {
		return nil, failedChallenge(ctx, pending, try)
	}
	if _, err := revoke(ctx, Revocation{SessionID: pending.id}); err != nil {
		return nil, err
	}
	return enter(ctx, app, &account{user: pending.user, twoFactor: pending.twoFactor, policy: pending.policy, access: pending.access}, client)
}

func verifyChallenge(ctx context.Context, userID, code string, client Client) (bool, error) {
	found, err := findFactor(ctx, userID)
	if err != nil || found == nil || found.enabled == nil {
		return false, err
	}
	used, err := found.verify(ctx, code, client)
	if err == nil && used == "" {
		RecordSecurity(ctx, SecurityEvent{UserID: &userID, Kind: challengeFailed, Client: client})
	}
	return used != "", err
}

func failedChallenge(ctx context.Context, pending *storedSession, try attempt) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, db, "UPDATE sessions SET two_factor_attempts = two_factor_attempts + 1 WHERE id = ?", pending.id); err != nil {
		return err
	}
	attempts, err := database.First(ctx, db, database.Value[int], "SELECT two_factor_attempts FROM sessions WHERE id = ?", pending.id)
	if err != nil {
		return err
	}
	try.failed(ctx, &pending.user.ID, invalidTwoFactorCodeWhy)
	if attempts == nil || *attempts < mostChallengeAttempts {
		return invalidCode()
	}
	if _, err := revoke(ctx, Revocation{SessionID: pending.id}); err != nil {
		return err
	}
	return fault.New(fault.Unauthorized, CodeTwoFactorExceeded, "too many invalid codes, sign in again")
}

func (a attempt) failed(ctx context.Context, userID *string, reason string) {
	RecordSecurity(ctx, SecurityEvent{UserID: userID, Kind: loginFailed, Subject: a.email, Client: a.client, Metadata: map[string]any{"reason": reason}})
}
