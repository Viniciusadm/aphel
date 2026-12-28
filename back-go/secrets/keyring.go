package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	keyBytes    = 32
	nonceBytes  = 12
	keyIDLength = 16
)

var (
	ErrKeyMissing = errors.New("encryption key is not configured")
	ErrKeyInvalid = errors.New("must be a base64 encoded 32-byte key")
	ErrKeyUnknown = errors.New("secret was encrypted with a key that is not in the keyring")
	ErrCorrupted  = errors.New("failed to decrypt secret")
)

type Sealed struct {
	KeyID      string
	Nonce      []byte
	Ciphertext []byte
}

type Keyring struct {
	currentID string
	ciphers   map[string]cipher.AEAD
}

func NewKeyring(current string, previous ...string) (*Keyring, error) {
	ring := &Keyring{ciphers: make(map[string]cipher.AEAD, 1+len(previous))}
	if current != "" {
		id, err := ring.add(current)
		if err != nil {
			return nil, fmt.Errorf("APP_ENCRYPTION_KEY %w", err)
		}
		ring.currentID = id
	}
	for _, key := range previous {
		if _, err := ring.add(key); err != nil {
			return nil, fmt.Errorf("APP_ENCRYPTION_PREVIOUS_KEYS %w", err)
		}
	}
	return ring, nil
}

func (r *Keyring) add(encoded string) (string, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(encoded))
	if err != nil || len(key) != keyBytes {
		return "", ErrKeyInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", ErrKeyInvalid
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", ErrKeyInvalid
	}
	digest := sha256.Sum256(key)
	id := hex.EncodeToString(digest[:])[:keyIDLength]
	r.ciphers[id] = aead
	return id, nil
}

func (r *Keyring) CurrentKeyID() (string, bool) {
	return r.currentID, r.currentID != ""
}

func (r *Keyring) Encrypt(plaintext, context []byte) (Sealed, error) {
	aead, ok := r.ciphers[r.currentID]
	if !ok {
		return Sealed{}, ErrKeyMissing
	}
	nonce := make([]byte, nonceBytes)
	rand.Read(nonce)
	return Sealed{
		KeyID:      r.currentID,
		Nonce:      nonce,
		Ciphertext: aead.Seal(nil, nonce, plaintext, context),
	}, nil
}

func (r *Keyring) Decrypt(value Sealed, context []byte) ([]byte, error) {
	aead, ok := r.ciphers[value.KeyID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrKeyUnknown, value.KeyID)
	}
	if len(value.Nonce) != nonceBytes {
		return nil, ErrCorrupted
	}
	plaintext, err := aead.Open(nil, value.Nonce, value.Ciphertext, context)
	if err != nil {
		return nil, ErrCorrupted
	}
	return plaintext, nil
}

func (r *Keyring) Seal(plaintext, context []byte) (string, error) {
	value, err := r.Encrypt(plaintext, context)
	if err != nil {
		return "", err
	}
	token := make([]byte, 0, 1+len(value.KeyID)+len(value.Nonce)+len(value.Ciphertext))
	token = append(token, byte(len(value.KeyID)))
	token = append(token, value.KeyID...)
	token = append(token, value.Nonce...)
	token = append(token, value.Ciphertext...)
	return base64.RawURLEncoding.EncodeToString(token), nil
}

func (r *Keyring) Open(token string, context []byte) ([]byte, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimSpace(token))
	if err != nil || len(raw) == 0 {
		return nil, ErrCorrupted
	}
	idEnd := 1 + int(raw[0])
	nonceEnd := idEnd + nonceBytes
	if len(raw) < nonceEnd {
		return nil, ErrCorrupted
	}
	return r.Decrypt(Sealed{
		KeyID:      string(raw[1:idEnd]),
		Nonce:      raw[idEnd:nonceEnd],
		Ciphertext: raw[nonceEnd:],
	}, context)
}
