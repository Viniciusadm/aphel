package database_test

import (
	"context"
	"errors"
	"testing"

	"aphel/database"
	"aphel/database/databasetest"
)

func TestStatementsInsideATransactionUseItsConnection(t *testing.T) {
	ctx := t.Context()
	wide := databasetest.Open(t)
	db, err := wide.Sibling(ctx, wide.Name(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := database.Exec(ctx, db, "CREATE TABLE notes (id INT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	write := func(ctx context.Context, id int) error {
		_, err := database.Exec(ctx, db, "INSERT INTO notes (id) VALUES (?)", id)
		return err
	}
	refusal := errors.New("refused")
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := write(ctx, 1); err != nil {
			return err
		}
		refused := db.Transaction(ctx, func(ctx context.Context, inner *database.Tx) error {
			if err := write(ctx, 2); err != nil {
				return err
			}
			_, err := inner.Attempt(ctx, func() error { return write(ctx, 3) })
			return errors.Join(err, refusal)
		})
		if !errors.Is(refused, refusal) {
			t.Errorf("the joined transaction answered %v", refused)
		}
		return write(ctx, 4)
	})
	if err != nil {
		t.Fatal(err)
	}
	kept, err := database.All(ctx, db, database.Value[int], "SELECT id FROM notes ORDER BY id")
	if err != nil || len(kept) != 2 || kept[0] != 1 || kept[1] != 4 {
		t.Fatalf("kept %v, %v", kept, err)
	}
}
