package main

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sync"
)

const copyWorkers = 6

func cloneDatabase(ctx context.Context, db *sql.DB, source, target string) error {
	statements := []string{
		fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", target),
		fmt.Sprintf("CREATE DATABASE `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci", target),
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	tables, err := tablesOf(ctx, db, source)
	if err != nil {
		return err
	}
	err = eachTable(ctx, db, 1, tables, func(connection *sql.Conn, table string) error {
		return createTable(ctx, connection, source, target, table)
	})
	if err != nil {
		return err
	}
	return eachTable(ctx, db, copyWorkers, tables, func(connection *sql.Conn, table string) error {
		return copyRows(ctx, connection, source, target, table)
	})
}

func tablesOf(ctx context.Context, db *sql.DB, schema string) (tables []string, err error) {
	err = query(ctx, db, func(rows *sql.Rows) error {
		var table string
		if err := rows.Scan(&table); err != nil {
			return err
		}
		tables = append(tables, table)
		return nil
	}, "SELECT table_name FROM information_schema.tables WHERE table_schema = ? AND table_type = 'BASE TABLE' ORDER BY 1", schema)
	return tables, err
}

func restoreDatabase(ctx context.Context, db *sql.DB, source, target string) error {
	expected, err := tablesOf(ctx, db, source)
	if err != nil {
		return err
	}
	current, err := tablesOf(ctx, db, target)
	if err != nil {
		return err
	}
	if !slices.Equal(expected, current) {
		return cloneDatabase(ctx, db, source, target)
	}
	changed := make(chan string, len(expected))
	err = eachTable(ctx, db, copyWorkers, expected, func(connection *sql.Conn, table string) error {
		different, err := tableChanged(ctx, connection, source, target, table)
		if different {
			changed <- table
		}
		return err
	})
	close(changed)
	if err != nil {
		return err
	}
	var tables []string
	for table := range changed {
		tables = append(tables, table)
	}
	return eachTable(ctx, db, 1, tables, func(connection *sql.Conn, table string) error {
		if _, err := connection.ExecContext(ctx, fmt.Sprintf("DROP TABLE `%s`.`%s`", target, table)); err != nil {
			return err
		}
		if err := createTable(ctx, connection, source, target, table); err != nil {
			return err
		}
		return copyRows(ctx, connection, source, target, table)
	})
}

func tableChanged(ctx context.Context, connection *sql.Conn, source, target, table string) (bool, error) {
	var state [2]struct {
		definition string
		checksum   sql.NullInt64
	}
	for index, schema := range []string{source, target} {
		var name string
		if err := connection.QueryRowContext(ctx, fmt.Sprintf("SHOW CREATE TABLE `%s`.`%s`", schema, table)).Scan(&name, &state[index].definition); err != nil {
			return false, err
		}
		if err := connection.QueryRowContext(ctx, fmt.Sprintf("CHECKSUM TABLE `%s`.`%s`", schema, table)).Scan(&name, &state[index].checksum); err != nil {
			return false, err
		}
	}
	return state[0] != state[1], nil
}

func eachTable(ctx context.Context, db *sql.DB, workers int, tables []string, work func(*sql.Conn, string) error) error {
	pending := make(chan string, len(tables))
	for _, table := range tables {
		pending <- table
	}
	close(pending)
	failures := make(chan error, workers)
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			connection, err := db.Conn(ctx)
			if err != nil {
				failures <- err
				return
			}
			defer connection.Close()
			if _, err := connection.ExecContext(ctx, "SET SESSION foreign_key_checks = 0, unique_checks = 0, group_concat_max_len = 100000"); err != nil {
				failures <- err
				return
			}
			for table := range pending {
				if err := work(connection, table); err != nil {
					failures <- fmt.Errorf("%s: %w", table, err)
					return
				}
			}
		})
	}
	group.Wait()
	close(failures)
	return <-failures
}

func createTable(ctx context.Context, connection *sql.Conn, source, target, table string) error {
	var name, definition string
	if err := connection.QueryRowContext(ctx, fmt.Sprintf("SHOW CREATE TABLE `%s`.`%s`", source, table)).Scan(&name, &definition); err != nil {
		return err
	}
	if _, err := connection.ExecContext(ctx, fmt.Sprintf("USE `%s`", target)); err != nil {
		return err
	}
	_, err := connection.ExecContext(ctx, definition)
	return err
}

func copyRows(ctx context.Context, connection *sql.Conn, source, target, table string) error {
	var columns string
	if err := connection.QueryRowContext(ctx, `SELECT GROUP_CONCAT(CONCAT(CHAR(96 USING utf8mb4), column_name, CHAR(96 USING utf8mb4)) ORDER BY ordinal_position)
		FROM information_schema.columns WHERE table_schema = ? AND table_name = ? AND generation_expression = ''`, source, table).Scan(&columns); err != nil {
		return err
	}
	_, err := connection.ExecContext(ctx, fmt.Sprintf("INSERT INTO `%s`.`%s` (%s) SELECT %s FROM `%s`.`%s`", target, table, columns, columns, source, table))
	return err
}
