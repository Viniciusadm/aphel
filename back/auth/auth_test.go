package auth

import (
	"encoding/json"
	"os"
	"testing"
)

type rustVectors struct {
	Passwords []struct {
		Password string `json:"password"`
		Hash     string `json:"hash"`
	} `json:"passwords"`
	Tokens []struct {
		Token  string `json:"token"`
		Digest string `json:"digest"`
	} `json:"tokens"`
}

func TestAcceptsRustCredentials(t *testing.T) {
	raw, err := os.ReadFile("testdata/rust.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors rustVectors
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors.Passwords) == 0 || len(vectors.Tokens) == 0 {
		t.Fatal("no vectors")
	}
	for _, vector := range vectors.Passwords {
		if !VerifyPassword(vector.Password, vector.Hash) {
			t.Fatalf("rejected %q", vector.Password)
		}
		if VerifyPassword(vector.Password+"x", vector.Hash) {
			t.Fatalf("accepted a wrong password for %q", vector.Password)
		}
	}
	for _, vector := range vectors.Tokens {
		if got := TokenDigest(vector.Token); got != vector.Digest {
			t.Fatalf("got %s, want %s", got, vector.Digest)
		}
	}
}

func TestRejectsMalformedHashes(t *testing.T) {
	for _, hash := range []string{
		"", "plain", "$argon2id$v=19$m=19456,t=2,p=1$$",
		"$argon2id$v=19$m=19456,t=0,p=1$AAAAAAAAAAA$AAAAAAAAAAA",
		"$argon2id$v=19$m=4294967295,t=2,p=1$AAAAAAAAAAA$AAAAAAAAAAA",
		"$argon2id$v=19$m=19456,t=2,p=1x$AAAAAAAAAAA$AAAAAAAAAAA",
	} {
		if VerifyPassword("secret", hash) {
			t.Fatalf("accepted %q", hash)
		}
	}
}
