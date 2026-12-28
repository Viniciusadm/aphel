package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
)

const tokenBytes = 32

func IssueToken() (token, digest string) {
	raw := make([]byte, tokenBytes)
	rand.Read(raw)
	token = hex.EncodeToString(raw)
	return token, TokenDigest(token)
}

func TokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
