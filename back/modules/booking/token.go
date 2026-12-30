package booking

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"

	"github.com/google/uuid"

	"aphel/fault"
	"aphel/secrets"
)

const (
	keySize       = 32
	idSize        = 16
	signatureSize = 16
	longestToken  = 96
	managePath    = "/book/manage/"
)

var tokenKey = secrets.Key{OwnerType: key, OwnerID: "default", Name: "booking_token_key"}

type signer []byte

func readSigner(ctx context.Context) (signer, error) {
	written, err := secrets.Reveal(ctx, tokenKey)
	if err != nil || written == nil {
		return nil, err
	}
	read, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimSpace(*written))
	if err != nil || len(read) != keySize {
		return nil, nil
	}
	return read, nil
}

func ownSigner(ctx context.Context) (signer, error) {
	known, err := readSigner(ctx)
	if err != nil || known != nil {
		return known, err
	}
	created := make([]byte, keySize)
	_, _ = rand.Read(created)
	if _, err := secrets.StoreIfAbsent(ctx, tokenKey, base64.RawURLEncoding.EncodeToString(created)); err != nil {
		return nil, err
	}
	known, err = readSigner(ctx)
	if err == nil && known == nil {
		err = fault.New(fault.Internal, "", "booking token key was not stored")
	}
	return known, err
}

func (s signer) signature(id []byte) []byte {
	mac := hmac.New(sha256.New, s)
	mac.Write(id)
	return mac.Sum(nil)[:signatureSize]
}

func (s signer) token(bookingID string) string {
	id := uuid.MustParse(bookingID)
	return base64.RawURLEncoding.EncodeToString(append(id[:], s.signature(id[:])...))
}

func splitToken(written string) (id, signature []byte) {
	written = strings.TrimSpace(written)
	if len(written) > longestToken {
		return nil, nil
	}
	content, err := base64.RawURLEncoding.Strict().DecodeString(written)
	if err != nil || len(content) != idSize+signatureSize {
		return nil, nil
	}
	return content[:idSize], content[idSize:]
}

func (s signer) verified(id, signature []byte) bool {
	return s != nil && hmac.Equal(signature, s.signature(id))
}

func randomSuffix() string {
	suffix := make([]byte, 3)
	_, _ = rand.Read(suffix)
	return hex.EncodeToString(suffix)
}
