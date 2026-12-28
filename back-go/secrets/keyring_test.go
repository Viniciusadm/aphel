package secrets

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

type sealedVector struct {
	Key       string `json:"key"`
	Context   string `json:"context"`
	Plaintext string `json:"plaintext"`
	Token     string `json:"token"`
}

func rustVectors(t *testing.T) []sealedVector {
	t.Helper()
	raw, err := os.ReadFile("testdata/rust.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []sealedVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) == 0 {
		t.Fatal("no vectors")
	}
	return vectors
}

func TestOpensSecretsSealedByRust(t *testing.T) {
	for _, vector := range rustVectors(t) {
		ring, err := NewKeyring(vector.Key)
		if err != nil {
			t.Fatal(err)
		}
		plaintext, err := ring.Open(vector.Token, []byte(vector.Context))
		if err != nil || string(plaintext) != vector.Plaintext {
			t.Fatalf("got %q, %v; want %q", plaintext, err, vector.Plaintext)
		}
		if _, err := ring.Open(vector.Token, []byte("other")); !errors.Is(err, ErrCorrupted) {
			t.Fatalf("another context opened the secret: %v", err)
		}
	}
}

func TestRotatedKeyStillOpens(t *testing.T) {
	vector := rustVectors(t)[0]
	next := base64.StdEncoding.EncodeToString(make([]byte, keyBytes))
	rotated, err := NewKeyring(next, vector.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rotated.Open(vector.Token, []byte(vector.Context)); err != nil {
		t.Fatal(err)
	}
	alone, err := NewKeyring(next)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := alone.Open(vector.Token, []byte(vector.Context)); !errors.Is(err, ErrKeyUnknown) {
		t.Fatalf("got %v", err)
	}
}

func TestRejectsBadInput(t *testing.T) {
	for _, key := range []string{"x", "", base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		if _, err := NewKeyring(base64.StdEncoding.EncodeToString(make([]byte, 32)), key); !errors.Is(err, ErrKeyInvalid) {
			t.Fatalf("key %q: %v", key, err)
		}
	}
	empty, err := NewKeyring("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := empty.Seal(nil, nil); !errors.Is(err, ErrKeyMissing) {
		t.Fatalf("got %v", err)
	}
	for _, token := range []string{"", "!", "EA", "_w"} {
		if _, err := empty.Open(token, nil); !errors.Is(err, ErrCorrupted) {
			t.Fatalf("token %q: %v", token, err)
		}
	}
}
