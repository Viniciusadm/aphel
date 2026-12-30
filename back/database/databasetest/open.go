package databasetest

import (
	"context"
	"os"
	"strings"
	"testing"

	"aphel/clock"
	"aphel/database"
)

const Variable = "APHEL_TEST_DATABASE_URL"

func Open(t *testing.T) *database.DB {
	t.Helper()
	server := os.Getenv(Variable)
	if server == "" {
		t.Skip(Variable + " is not set")
	}
	name := "aphel_test_" + strings.ReplaceAll(clock.NewID(), "-", "")
	run := func(statement string) {
		if err := database.Server(context.Background(), server, func(session *database.Session) error { return session.Script(context.Background(), statement) }); err != nil {
			t.Fatal(err)
		}
	}
	run("CREATE DATABASE " + name + " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	t.Cleanup(func() { run("DROP DATABASE " + name) })
	db, err := database.Open(t.Context(), strings.TrimSuffix(server, "/")+"/"+name, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
