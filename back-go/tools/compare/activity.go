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

const logLock = "statement-log:"

type StatementLog struct {
	db     *sql.DB
	holder *sql.Conn
	since  string
}

func startLogging(ctx context.Context, db *sql.DB, name string) (*StatementLog, error) {
	holder, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	log := &StatementLog{db: db, holder: holder}
	if _, err := holder.ExecContext(ctx, "DO GET_LOCK(?, 0)", logLock+name); err != nil {
		return nil, err
	}
	if err := log.index(ctx); err != nil {
		return nil, err
	}
	return log, executeAll(ctx, db, "SET GLOBAL log_output = 'TABLE'", "SET GLOBAL general_log = ON")
}

func (l *StatementLog) index(ctx context.Context) error {
	var plain bool
	err := l.db.QueryRowContext(ctx, "SELECT engine = 'CSV' FROM information_schema.tables WHERE table_schema = 'mysql' AND table_name = 'general_log'").Scan(&plain)
	if err != nil || !plain {
		return err
	}
	if shared, err := l.shared(ctx); err != nil || shared {
		return err
	}
	return executeAll(ctx, l.db, "SET GLOBAL general_log = OFF", "TRUNCATE mysql.general_log",
		"ALTER TABLE mysql.general_log ENGINE = MyISAM, ADD INDEX moment (event_time)")
}

func (l *StatementLog) shared(ctx context.Context) (shared bool, err error) {
	err = l.db.QueryRowContext(ctx, "SELECT COUNT(*) > 1 FROM performance_schema.metadata_locks WHERE object_type = 'USER LEVEL LOCK' AND object_name LIKE ?", logLock+"%").Scan(&shared)
	return shared, err
}

func (l *StatementLog) restart(ctx context.Context) error {
	shared, err := l.shared(ctx)
	if err == nil && !shared {
		err = executeAll(ctx, l.db, "TRUNCATE mysql.general_log")
	}
	if err != nil {
		return err
	}
	if err := executeAll(ctx, l.db, "SET GLOBAL general_log = ON"); err != nil {
		return err
	}
	return l.db.QueryRowContext(ctx, "SELECT CAST(UTC_TIMESTAMP(6) AS CHAR)").Scan(&l.since)
}

func (l *StatementLog) stop(ctx context.Context) error {
	defer l.holder.Close()
	shared, err := l.shared(ctx)
	if err == nil && !shared {
		err = executeAll(ctx, l.db, "SET GLOBAL general_log = OFF", "TRUNCATE mysql.general_log")
	}
	if err != nil {
		return err
	}
	_, err = l.holder.ExecContext(ctx, "DO RELEASE_ALL_LOCKS()")
	return err
}

func executeAll(ctx context.Context, db *sql.DB, statements ...string) error {
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func (l *StatementLog) read(ctx context.Context, user string) (map[string]int64, error) {
	statements := map[string]int64{}
	err := query(ctx, l.db, func(rows *sql.Rows) error {
		var statement string
		if err := rows.Scan(&statement); err != nil {
			return err
		}
		statements[normalize(statement)]++
		return nil
	}, `SELECT COALESCE(CONVERT(argument USING utf8mb4), '(binary)') FROM mysql.general_log
		WHERE command_type IN ('Execute', 'Query') AND argument NOT LIKE 'SET %' AND user_host LIKE CONCAT(?, '[%') AND event_time >= ?`, user, l.since)
	return statements, err
}

func normalize(statement string) string {
	if strings.HasPrefix(statement, "INSERT") && strings.Contains(statement, "'outbox.dispatch'") {
		return dispatchRequest
	}
	statement = strings.Join(strings.Fields(literals.ReplaceAllString(statement, "?")), " ")
	return tuples.ReplaceAllString(lists.ReplaceAllString(statement, "?"), "(?)")
}

func (l *StatementLog) activity(ctx context.Context, schema, user string) (Activity, error) {
	activity := Activity{writes: map[string]int64{}}
	var err error
	if activity.statements, err = l.read(ctx, user); err != nil {
		return activity, err
	}
	err = query(ctx, l.db, func(rows *sql.Rows) error {
		var table string
		var writes, reads int64
		if err := rows.Scan(&table, &writes, &reads); err != nil {
			return err
		}
		activity.writes[table] = writes
		activity.rowsRead += reads
		return nil
	}, `SELECT object_name, count_write, count_fetch FROM performance_schema.table_io_waits_summary_by_table
		WHERE object_type = 'TABLE' AND object_schema = ? AND count_star > 0`, schema)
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
