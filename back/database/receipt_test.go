package database_test

import (
	"context"
	"errors"
	"testing"

	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
)

func TestDurableMutationsApplyOnce(t *testing.T) {
	db := databasetest.Open(t)
	ctx := t.Context()
	if _, err := database.Exec(ctx, db, "CREATE TABLE mutation_receipts (id CHAR(36) NOT NULL PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	nothing := func(context.Context, *database.Tx) error { return nil }
	once := database.Once(ctx, "one")
	if err := db.Transaction(once, nothing); err != nil {
		t.Fatal(err)
	}
	if applied, err := db.Applied(ctx, "one"); err != nil || !applied {
		t.Fatalf("%t, %v", applied, err)
	}
	refused(t, db.Transaction(once, nothing), database.CodeSeveralTransactions)
	refused(t, db.Transaction(database.Once(ctx, "one"), nothing), database.CodeAlreadyApplied)
	if err := db.Transaction(database.Detached(once), nothing); err != nil {
		t.Error(err)
	}
	nested := database.Once(ctx, "two")
	refused(t, db.Transaction(nested, func(context.Context, *database.Tx) error { return db.Transaction(nested, nothing) }), database.CodeSeveralTransactions)
	if err := db.Finish(nested); err != nil {
		t.Error(err)
	}
	if applied, err := db.Applied(ctx, "two"); err != nil || !applied {
		t.Errorf("%t, %v", applied, err)
	}
}

func refused(t *testing.T, err error, code string) {
	t.Helper()
	var known *fault.Error
	if !errors.As(err, &known) || known.Code != code {
		t.Errorf("expected %s, found %v", code, err)
	}
}
