package secrets

import (
	"context"
	"errors"
	"strings"
	"sync"
	"unicode/utf8"

	"aphel/clock"
	"aphel/config"
	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

const (
	longestSecret     = 8 * 1024
	organizationOwner = "organization"
	organizationID    = "default"
)

type Key struct {
	OwnerType string
	OwnerID   string
	Name      string
}

func Organization(name string) Key { return Key{organizationOwner, organizationID, name} }

func (k Key) context() []byte {
	return []byte(strings.Join([]string{"aphel:secret", k.OwnerType, k.OwnerID, k.Name}, ":"))
}

var installed = sync.OnceValues(func() (*Keyring, error) {
	settings := config.EncryptionFromEnvironment()
	return NewKeyring(settings.Key, settings.Previous...)
})

func Installed() (*Keyring, error) {
	ring, err := installed()
	if err != nil {
		return nil, failure(err)
	}
	return ring, nil
}

func EncryptText(text, context string) (Sealed, error) {
	ring, err := Installed()
	if err != nil {
		return Sealed{}, err
	}
	sealed, err := ring.Encrypt([]byte(text), []byte(context))
	return sealed, failure(err)
}

func DecryptText(sealed Sealed, context string) (string, error) {
	ring, err := Installed()
	if err != nil {
		return "", err
	}
	plaintext, err := ring.Decrypt(sealed, []byte(context))
	if err != nil {
		return "", failure(err)
	}
	if !utf8.Valid(plaintext) {
		return "", fault.New(fault.Internal, "", "stored secret is not valid UTF-8")
	}
	return string(plaintext), nil
}

func (s *Sealed) Targets() []any { return []any{&s.KeyID, &s.Nonce, &s.Ciphertext} }

func Reveal(ctx context.Context, key Key) (*string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	sealed, err := database.First(ctx, db, func(row database.Row) (found Sealed, err error) {
		return found, row.Scan(found.Targets()...)
	}, "SELECT key_id, nonce, ciphertext FROM secrets WHERE owner_type = ? AND owner_id = ? AND name = ?", key.OwnerType, key.OwnerID, key.Name)
	if err != nil || sealed == nil {
		return nil, err
	}
	text, err := DecryptText(*sealed, string(key.context()))
	return &text, err
}

func Store(ctx context.Context, tx *database.Tx, key Key, value string) error {
	if len(value) > longestSecret {
		return fault.Newf(fault.Validation, "", "secret must have at most %d bytes", longestSecret)
	}
	sealed, err := EncryptText(value, string(key.context()))
	if err != nil {
		return err
	}
	now := clock.Now()
	_, err = database.Exec(ctx, tx, "INSERT INTO secrets (id, owner_type, owner_id, name, key_id, nonce, ciphertext, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE key_id = VALUES(key_id), nonce = VALUES(nonce), ciphertext = VALUES(ciphertext), updated_at = VALUES(updated_at)",
		clock.NewID(), key.OwnerType, key.OwnerID, key.Name, sealed.KeyID, sealed.Nonce, sealed.Ciphertext, now, now)
	return err
}

func Remove(ctx context.Context, tx *database.Tx, key Key) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM secrets WHERE owner_type = ? AND owner_id = ? AND name = ?", key.OwnerType, key.OwnerID, key.Name)
	return err
}

func failure(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrKeyMissing):
		return fault.New(fault.Configuration, "", "APP_ENCRYPTION_KEY is not configured")
	case errors.Is(err, ErrKeyInvalid), errors.Is(err, ErrKeyUnknown):
		return fault.New(fault.Configuration, "", err.Error())
	}
	return fault.Wrap(err, "could not read or write a secret")
}
