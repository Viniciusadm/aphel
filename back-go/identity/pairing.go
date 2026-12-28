package identity

import (
	"context"
	"crypto/rand"
	"net/http"
	"strings"
	"time"

	"aphel/access"
	"aphel/auth"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/tenant"
)

const (
	pairingLetters = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	pairingLength  = 8
	pairingTime    = 15 * time.Minute
)

type PairDeviceRequest struct {
	_    payload.Strict
	Code string `json:"code"`
}

type pairing struct {
	Device *Credential `json:"device"`
	Code   string      `json:"pairing_code"`
}

type pairedDevice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *Credential) openPairing() (code string) {
	letters := make([]byte, pairingLength)
	rand.Read(letters)
	for index, value := range letters {
		letters[index] = pairingLetters[int(value)%len(pairingLetters)]
	}
	code = string(letters[:pairingLength/2]) + "-" + string(letters[pairingLength/2:])
	digest := auth.TokenDigest(code)
	c.CodeDigest, c.Pairing = &digest, &clock.Moment{Time: clock.Now().Add(pairingTime)}
	return code
}

func listDevices(ctx context.Context) ([]Credential, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	return listCredentials(ctx, deviceToken, nil)
}

func createDevice(ctx context.Context, request CreateTokenRequest) (*pairing, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	device, _, err := draftCredential(ctx, deviceToken, request)
	if err != nil {
		return nil, err
	}
	code := device.openPairing()
	return &pairing{device, code}, issueCredential(ctx, device)
}

func renewPairing(ctx context.Context, id string) (*pairing, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	device, err := findCredential(ctx, id)
	if err != nil {
		return nil, err
	}
	if device.Kind != deviceToken || device.Revoked != nil {
		return nil, credentialNotFound()
	}
	before := audited(device.Pairing)
	code := device.openPairing()
	changes := []change.Field{{Field: "pairing_expires_at", Old: before, New: audited(device.Pairing)}}
	return &pairing{device, code}, credentials.Act(ctx, pairingVerb, device, changes, savePairing)
}

func savePairing(ctx context.Context, q database.Querier, device *Credential) error {
	_, err := database.Exec(ctx, q, "UPDATE api_tokens SET pairing_code_hash = ?, pairing_expires_at = ? WHERE id = ?", device.CodeDigest, device.Pairing, device.ID)
	return err
}

func pairDevice(ctx context.Context, written string) (device *Credential, secret string, err error) {
	code := strings.ToUpper(strings.Map(func(letter rune) rune {
		if letter >= '0' && letter <= '9' || letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z' {
			return letter
		}
		return -1
	}, written))
	if len(code) != pairingLength {
		return nil, "", invalidPairing()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, "", err
	}
	now := clock.Now()
	device, err = credentials.Table.First(ctx, db,
		"WHERE pairing_code_hash = ? AND kind = 'device' AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?) AND pairing_expires_at > ?",
		auth.TokenDigest(code[:pairingLength/2]+"-"+code[pairingLength/2:]), now, now)
	if err != nil {
		return nil, "", err
	}
	if device == nil {
		return nil, "", invalidPairing()
	}
	secret, device.Pairing = device.renew(), nil
	acting := access.System()
	acting.Service = &access.Service{Kind: deviceToken, ID: device.ID}
	changes := []change.Field{{Field: "paired_at", New: clock.Offset(now)}}
	return device, secret, credentials.Act(access.With(ctx, acting), pairedVerb, device, changes, completePairing)
}

func completePairing(ctx context.Context, q database.Querier, device *Credential) error {
	updated, err := database.Exec(ctx, q, "UPDATE api_tokens SET token_hash = ?, pairing_code_hash = NULL, pairing_expires_at = NULL "+
		"WHERE id = ? AND pairing_code_hash IS NOT NULL AND revoked_at IS NULL", device.Digest, device.ID)
	if err == nil && updated == 0 {
		return invalidPairing()
	}
	return err
}

func invalidPairing() error {
	return fault.New(fault.Unauthorized, "invalid_pairing_code", "the pairing code is invalid or expired; ask an administrator for a new one")
}

func requireAppHeader(r *http.Request) error {
	if strings.EqualFold(r.Header.Get("X-Requested-With"), "aphel") {
		return nil
	}
	return fault.New(fault.Forbidden, "csrf_header_missing", "requests that change data must send the X-Requested-With: aphel header")
}
