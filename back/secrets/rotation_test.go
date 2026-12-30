package secrets

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/tenant"
)

const columns = " (id CHAR(36) PRIMARY KEY, owner_type VARCHAR(64) NOT NULL, owner_id VARCHAR(64) NOT NULL, name VARCHAR(64) NOT NULL, key_id CHAR(16) NOT NULL, " +
	"nonce VARBINARY(12) NOT NULL, ciphertext BLOB NOT NULL, created_at DATETIME(6) NOT NULL, updated_at DATETIME(6) NOT NULL, UNIQUE KEY (owner_type, owner_id, name));"

func keyOf(letter string) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte(letter), keyBytes))
}

func useKeys(t *testing.T, current string, previous ...string) {
	t.Helper()
	ring, err := NewKeyring(current, previous...)
	if err != nil {
		t.Fatal(err)
	}
	before := installed
	installed = func() (*Keyring, error) { return ring, nil }
	t.Cleanup(func() { installed = before })
}

func openVault(t *testing.T) (context.Context, *database.DB) {
	t.Helper()
	db := databasetest.Open(t)
	err := db.Session(t.Context(), func(session *database.Session) error {
		return session.Script(t.Context(), "CREATE TABLE secrets"+columns+"CREATE TABLE installation_secrets"+columns)
	})
	if err != nil {
		t.Fatal(err)
	}
	return tenant.With(t.Context(), tenant.New("t", db)), db
}

func store(ctx context.Context, db *database.DB, key Key, value string) error {
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return Store(ctx, tx, key, value) })
}

func TestRotationSealsEverythingWithTheCurrentKey(t *testing.T) {
	ctx, db := openVault(t)
	useKeys(t, keyOf("a"))
	many := rotationBatch + 5
	for index := range many {
		if _, err := StoreIfAbsent(ctx, Organization(fmt.Sprint("n", index)), fmt.Sprint("value ", index)); err != nil {
			t.Fatal(err)
		}
	}
	installation := Key{"console", "one", "token"}
	if _, err := StoreInstallationIfAbsent(ctx, db, installation, "of the server"); err != nil {
		t.Fatal(err)
	}
	useKeys(t, keyOf("b"), keyOf("a"))
	if _, err := StoreIfAbsent(ctx, Organization("recent"), "already new"); err != nil {
		t.Fatal(err)
	}
	if report, err := Rotate(ctx, db); err != nil || report.Rotated != int64(many+1) || report.Current != int64(many+2) {
		t.Fatalf("%+v, %v", report, err)
	}
	if report, err := Rotate(ctx, db); err != nil || report.Rotated != 0 {
		t.Errorf("a second rotation: %+v, %v", report, err)
	}
	useKeys(t, keyOf("b"))
	last := many - 1
	if value, err := Reveal(ctx, Organization(fmt.Sprint("n", last))); err != nil || value == nil || *value != fmt.Sprint("value ", last) {
		t.Errorf("the old key is still needed: %v", err)
	}
	if value, err := RevealInstallation(ctx, db, installation); err != nil || value == nil || *value != "of the server" {
		t.Errorf("the old key is still needed by the installation: %v", err)
	}
}

func TestRotationStopsWhenAKeyIsUnknown(t *testing.T) {
	ctx, db := openVault(t)
	useKeys(t, keyOf("a"))
	if err := store(ctx, db, Organization("lost"), "x"); err != nil {
		t.Fatal(err)
	}
	useKeys(t, keyOf("b"))
	if report, err := Rotate(ctx, db); fault.From(err).Kind != fault.Configuration || report.Rotated != 0 {
		t.Errorf("%+v, %v", report, err)
	}
	useKeys(t, "")
	if _, err := Rotate(ctx, db); fault.From(err).Kind != fault.Configuration {
		t.Errorf("without a key: %v", err)
	}
	useKeys(t, keyOf("a"))
	if value, err := Reveal(ctx, Organization("lost")); err != nil || *value != "x" {
		t.Errorf("the secret was damaged: %v", err)
	}
}

func TestSecretsBelongToTheirOwner(t *testing.T) {
	ctx, db := openVault(t)
	useKeys(t, keyOf("a"))
	mine, other := Key{"plugin", "one", "token"}, Key{"plugin", "two", "token"}
	for _, key := range []Key{mine, other} {
		if err := store(ctx, db, key, "of "+key.OwnerID); err != nil {
			t.Fatal(err)
		}
	}
	if added, err := StoreIfAbsent(ctx, mine, "again"); err != nil || added {
		t.Errorf("an existing secret was replaced: %t, %v", added, err)
	}
	if err := store(ctx, db, mine, strings.Repeat("x", Longest+1)); fault.From(err).Kind != fault.Validation {
		t.Errorf("a huge secret: %v", err)
	}
	if err := store(ctx, db, mine, "newer"); err != nil {
		t.Fatal(err)
	}
	if value, err := Reveal(ctx, mine); err != nil || *value != "newer" {
		t.Errorf("got %v", err)
	}
	if found, err := Configured(ctx, "plugin", "two", "one", "three"); err != nil || len(found) != 2 || found[0] != mine {
		t.Errorf("configured %v, %v", found, err)
	}
	if _, err := database.Exec(ctx, db, "UPDATE secrets a JOIN secrets b ON b.owner_id = 'one' SET a.nonce = b.nonce, a.ciphertext = b.ciphertext WHERE a.owner_id = 'two'"); err != nil {
		t.Fatal(err)
	}
	if _, err := Reveal(ctx, other); !errors.Is(err, ErrCorrupted) {
		t.Errorf("the secret of one owner opened for another: %v", err)
	}
	if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return RemoveOwner(ctx, tx, "plugin", "one") }); err != nil {
		t.Fatal(err)
	}
	if value, err := Reveal(ctx, mine); err != nil || value != nil {
		t.Errorf("a removed secret answered %v, %v", value, err)
	}
	if found, err := Configured(ctx, "plugin", "one", "two"); err != nil || len(found) != 1 {
		t.Errorf("left %v, %v", found, err)
	}
}
