package migrate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"slices"
	"time"

	"aphel/database"
	"aphel/fault"
)

const (
	history = "CREATE TABLE IF NOT EXISTS _sqlx_migrations (version BIGINT PRIMARY KEY, description TEXT NOT NULL, " +
		"installed_on TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP, success BOOLEAN NOT NULL, " +
		"checksum BLOB NOT NULL, execution_time BIGINT NOT NULL)"
	lockSeed = 0x3d32ad9e
)

type done struct {
	version  int64
	success  bool
	checksum []byte
}

func Apply(ctx context.Context, db *database.DB, scripts []Script) error {
	return db.Session(ctx, func(session *database.Session) error {
		return locked(ctx, session, db.Name(), func() error { return applyScripts(ctx, session, scripts) })
	})
}

func locked(ctx context.Context, session *database.Session, name string, work func() error) error {
	lock := fmt.Sprintf("%x", lockSeed*int64(crc32.ChecksumIEEE([]byte(name))))
	if _, err := database.All(ctx, session, database.Value[*int64], "SELECT GET_LOCK(?, -1)", lock); err != nil {
		return err
	}
	failed := work()
	_, err := database.All(context.WithoutCancel(ctx), session, database.Value[*int64], "SELECT RELEASE_LOCK(?)", lock)
	return errors.Join(failed, err)
}

func applyScripts(ctx context.Context, session *database.Session, scripts []Script) error {
	if _, err := database.Exec(ctx, session, history); err != nil {
		return err
	}
	applied, err := database.All(ctx, session, func(row database.Row) (found done, err error) {
		return found, row.Scan(&found.version, &found.success, &found.checksum)
	}, "SELECT version, success, checksum FROM _sqlx_migrations ORDER BY version")
	if err != nil {
		return err
	}
	if err := check(applied, scripts); err != nil {
		return err
	}
	for _, script := range scripts {
		known := slices.ContainsFunc(applied, func(one done) bool { return one.version == script.Version })
		if known {
			continue
		}
		if err := script.apply(ctx, session); err != nil {
			return err
		}
	}
	return nil
}

func check(applied []done, scripts []Script) error {
	for _, one := range applied {
		index := slices.IndexFunc(scripts, func(script Script) bool { return script.Version == one.version })
		switch {
		case !one.success:
			return refused("migration %d is partially applied; fix and remove row from `_sqlx_migrations` table", one.version)
		case index < 0:
			return refused("migration %d was previously applied but is missing in the resolved migrations", one.version)
		case !bytes.Equal(scripts[index].checksum(), one.checksum):
			return refused("migration %d was previously applied but has been modified", one.version)
		}
	}
	return nil
}

func refused(format string, version int64) error {
	return fault.Newf(fault.Persistence, "", format, version)
}

func (s Script) apply(ctx context.Context, session *database.Session) error {
	started := time.Now()
	_, err := database.Exec(ctx, session, "INSERT INTO _sqlx_migrations (version, description, success, checksum, execution_time) VALUES (?, ?, FALSE, ?, -1)",
		s.Version, s.Description, s.checksum())
	if err != nil {
		return err
	}
	if err := session.Script(ctx, s.SQL); err != nil {
		return fault.Newf(fault.Persistence, "", "while executing migration %d: %v", s.Version, err)
	}
	_, err = database.Exec(ctx, session, "UPDATE _sqlx_migrations SET success = TRUE, execution_time = ? WHERE version = ?",
		time.Since(started).Nanoseconds(), s.Version)
	return err
}
