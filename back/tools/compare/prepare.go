package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	nowhere = "127.0.0.1:1"
)

type Prepared struct {
	Fingerprint string
	Variables   map[string]string
	Cookies     map[string]map[string]string
}

func (o Options) variant() string {
	name := strings.TrimSuffix(filepath.Base(o.setup), ".json")
	if name == "setup" {
		return ""
	}
	return "_" + name
}

func (o Options) base() string { return o.schemas + "_base" + o.variant() }

func (o Options) migrated() string { return o.schemas + "_migrated" }

func prepare(ctx context.Context, db *sql.DB, options Options) (Prepared, error) {
	state := filepath.Join(options.work, "prepared"+options.variant()+".json")
	fingerprint, err := fingerprintOf(options.left, options.setup)
	if err != nil {
		return Prepared{}, err
	}
	var prepared Prepared
	if raw, err := os.ReadFile(state); err == nil && json.Unmarshal(raw, &prepared) == nil && prepared.Fingerprint == fingerprint {
		return prepared, nil
	}
	os.Remove(state)
	fmt.Println("preparando o banco de referência…")
	prepared, err = build(ctx, db, options)
	if err != nil {
		return prepared, err
	}
	prepared.Fingerprint = fingerprint
	raw, err := json.Marshal(prepared)
	if err != nil {
		return prepared, err
	}
	return prepared, os.WriteFile(state, raw, 0o600)
}

func build(ctx context.Context, db *sql.DB, options Options) (prepared Prepared, err error) {
	if err := migrated(ctx, db, options); err != nil {
		return prepared, fmt.Errorf("migrate: %w", err)
	}
	if err := restoreDatabase(ctx, db, options.migrated(), options.base()); err != nil {
		return prepared, err
	}
	ctx, stop := context.WithCancel(ctx)
	side := &Side{name: "base", binary: options.left, schema: options.base(), port: options.port, server: options.server, logs: options.work}
	defer func() { stop(); side.stop() }()
	side.inherit(Prepared{Variables: map[string]string{}})
	if err := side.start(ctx); err != nil {
		return prepared, err
	}
	setup, err := loadScenario(options.setup)
	if err != nil {
		return prepared, err
	}
	for _, step := range setup.Steps {
		if err := setupStep(ctx, db, side, step); err != nil {
			return prepared, err
		}
	}
	if err := side.drain(ctx, db); err != nil {
		return prepared, err
	}
	_, err = db.ExecContext(ctx, "UPDATE "+options.base()+".scheduled_jobs SET enabled = 0")
	return Prepared{Variables: side.variables, Cookies: side.cookies}, err
}

func migrated(ctx context.Context, db *sql.DB, options Options) error {
	mark := filepath.Join(options.work, "migrated")
	fingerprint, err := fingerprintOf(options.left)
	if err != nil {
		return err
	}
	if raw, err := os.ReadFile(mark); err == nil && string(raw) == fingerprint {
		return nil
	}
	os.Remove(mark)
	for _, statement := range []string{"DROP DATABASE IF EXISTS " + options.migrated(), "CREATE DATABASE " + options.migrated()} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	side := &Side{name: "migrate", binary: options.left, schema: options.migrated(), server: options.server, logs: options.work}
	if err := side.migrate(ctx); err != nil {
		return err
	}
	return os.WriteFile(mark, []byte(fingerprint), 0o600)
}

func setupStep(ctx context.Context, db *sql.DB, side *Side, step Step) error {
	if step.Worker {
		return side.drain(ctx, db)
	}
	if step.SQL != "" {
		return side.arrange(ctx, db, step.SQL)
	}
	reply, err := side.send(ctx, step)
	if err != nil {
		return err
	}
	if reply.Status != step.Expect {
		return fmt.Errorf("setup %s: status %d: %s", step.title(), reply.Status, string(reply.Body))
	}
	return side.save(step, reply)
}

func fingerprintOf(paths ...string) (string, error) {
	digest := sha256.New()
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(digest, file)
		if err = errors.Join(err, file.Close()); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func ensureKey(work string) error {
	path := filepath.Join(work, "key")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		digest := sha256.Sum256([]byte("aphel-compare"))
		raw = []byte(base64.StdEncoding.EncodeToString(digest[:]))
		err = os.WriteFile(path, raw, 0o600)
	}
	if err != nil {
		return err
	}
	return os.Setenv("APP_ENCRYPTION_KEY", string(raw))
}

func stayOffline() error {
	return errors.Join(os.Setenv("HTTPS_PROXY", "http://"+nowhere), os.Setenv("NO_PROXY", "127.0.0.1,localhost"))
}
