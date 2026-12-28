package database_test

import (
	"context"
	"errors"
	"testing"

	"aphel/database"
	"aphel/database/databasetest"
)

type notes struct{ written []string }

func (n *notes) Mark() func() {
	kept := len(n.written)
	return func() { n.written = n.written[:kept] }
}

func TestRefusedAttemptsLeaveNothingBehind(t *testing.T) {
	db := databasetest.Open(t)
	ctx := t.Context()
	if _, err := database.Exec(ctx, db, "CREATE TABLE attempts (id INT NOT NULL PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	refusal, ran := errors.New("no"), 0
	kept := &notes{}
	err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		add := func(id int, answer error) (refused, failed error) {
			return tx.Attempt(ctx, func() error {
				tx.AfterCommit(func(context.Context) { ran++ })
				kept.written = append(kept.written, "x")
				if _, err := database.Exec(ctx, tx, "INSERT INTO attempts VALUES (?)", id); err != nil {
					return err
				}
				return answer
			})
		}
		database.Attached(tx, "notes", func() *notes { return kept })
		if refused, failed := add(1, refusal); refused != refusal || failed != nil {
			t.Errorf("%v, %v", refused, failed)
		}
		if refused, failed := add(2, nil); refused != nil || failed != nil {
			t.Errorf("%v, %v", refused, failed)
		}
		return nil
	})
	total, counted := database.First(ctx, db, database.Value[int], "SELECT SUM(id) FROM attempts")
	if err != nil || counted != nil || *total != 2 || ran != 1 || len(kept.written) != 1 {
		t.Errorf("%v, %v, %v, %d, %v", err, counted, total, ran, kept.written)
	}
}
