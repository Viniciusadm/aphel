package main

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
)

type Activity struct {
	statements map[string]int64
	writes     map[string]int64
	rowsRead   int64
}

var literals = regexp.MustCompile(`'(?:[^'\\]|\\.|'')*'|\b[0-9]+(?:\.[0-9]+)?\b|\bNULL\b`)

var lists = regexp.MustCompile(`\?(?:\s*,\s*\?)+`)

var tuples = regexp.MustCompile(`\(\?\)(?:\s*,\s*\(\?\))+`)

const dispatchRequest = "(request to dispatch events)"

func startLogging(ctx context.Context, db *sql.DB) error {
	return executeAll(ctx, db, "SET GLOBAL log_output = 'TABLE'", "SET GLOBAL general_log = ON")
}

func stopLogging(ctx context.Context, db *sql.DB) error {
	return executeAll(ctx, db, "SET GLOBAL general_log = OFF", "TRUNCATE mysql.general_log")
}

func executeAll(ctx context.Context, db *sql.DB, statements ...string) error {
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func readStatements(ctx context.Context, db *sql.DB, user string) (map[string]int64, error) {
	statements := map[string]int64{}
	err := query(ctx, db, func(rows *sql.Rows) error {
		var statement string
		if err := rows.Scan(&statement); err != nil {
			return err
		}
		statements[normalize(statement)]++
		return nil
	}, `SELECT COALESCE(CONVERT(argument USING utf8mb4), '(binary)') FROM mysql.general_log
		WHERE command_type IN ('Execute', 'Query') AND argument NOT LIKE 'SET %' AND user_host LIKE CONCAT(?, '[%')`, user)
	return statements, err
}

func normalize(statement string) string {
	if strings.HasPrefix(statement, "INSERT") && strings.Contains(statement, "'outbox.dispatch'") {
		return dispatchRequest
	}
	statement = strings.Join(strings.Fields(literals.ReplaceAllString(statement, "?")), " ")
	return tuples.ReplaceAllString(lists.ReplaceAllString(statement, "?"), "(?)")
}

func readActivity(ctx context.Context, db *sql.DB, schema, user string) (Activity, error) {
	activity := Activity{writes: map[string]int64{}}
	var err error
	if activity.statements, err = readStatements(ctx, db, user); err != nil {
		return activity, err
	}
	err = query(ctx, db, func(rows *sql.Rows) error {
		var table string
		var writes, reads int64
		if err := rows.Scan(&table, &writes, &reads); err != nil {
			return err
		}
		activity.writes[table] = writes
		activity.rowsRead += reads
		return nil
	}, `SELECT object_name, count_write, count_fetch FROM performance_schema.table_io_waits_summary_by_table
		WHERE object_schema = ? AND count_star > 0`, schema)
	return activity, err
}

func (a Activity) since(before Activity) Activity {
	delta := Activity{statements: map[string]int64{}, writes: map[string]int64{}, rowsRead: a.rowsRead - before.rowsRead}
	for table, now := range a.writes {
		if now > before.writes[table] {
			delta.writes[table] = now - before.writes[table]
		}
	}
	for statement, now := range a.statements {
		if now > before.statements[statement] {
			delta.statements[statement] = now - before.statements[statement]
		}
	}
	return delta
}
