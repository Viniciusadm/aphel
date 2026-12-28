package modadmin

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/google/uuid"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
)

const recordType = "module"

type state struct {
	Key         string
	Enabled     bool
	Settings    settings
	Version     string
	EnabledAt   *time.Time
	DisabledAt  *time.Time
	ExportedAt  *time.Time
	PurgedAt    *time.Time
	UpdatedAt   time.Time
	neverStored bool
}

func (s *state) exportIsCurrent() bool {
	return s.ExportedAt != nil && (s.DisabledAt == nil || !s.ExportedAt.Before(*s.DisabledAt))
}

func recordID(key string) string {
	digest := sha256.Sum256([]byte("module:" + key))
	id := uuid.UUID(digest[:16])
	id[6] = id[6]&0x0f | 0x80
	id[8] = id[8]&0x3f | 0x80
	return id.String()
}

func states(ctx context.Context) (map[string]*state, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, func(row database.Row) (*state, error) {
		var one state
		var kept database.Stored[settings]
		err := row.Scan(&one.Key, &one.Enabled, &kept, &one.Version, &one.EnabledAt, &one.DisabledAt, &one.ExportedAt, &one.PurgedAt, &one.UpdatedAt)
		one.Settings = kept.Value
		return &one, err
	}, "SELECT module_key, enabled, settings, installed_version, enabled_at, disabled_at, data_exported_at, data_purged_at, updated_at FROM installed_modules")
	byKey := make(map[string]*state, len(found))
	for _, one := range found {
		byKey[one.Key] = one
	}
	return byKey, err
}

type step func(context.Context, *database.Tx) error

func (s *state) save(ctx context.Context, event string, payload any, changes []change.Field, steps ...step) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for _, step := range steps {
			if err := step(ctx, tx); err != nil {
				return err
			}
		}
		return s.write(ctx, tx, event, payload, changes)
	})
}

func (s *state) write(ctx context.Context, tx *database.Tx, event string, payload any, changes []change.Field) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	var author *string
	if !scope.IsSystem() {
		author = &scope.UserID
	}
	kept := s.Settings
	if kept == nil {
		kept = settings{}
	}
	written, err := database.JSON(kept)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO installed_modules (module_key, enabled, settings, installed_version, enabled_at, disabled_at, "+
		"data_exported_at, data_purged_at, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE enabled = VALUES(enabled), settings = VALUES(settings), installed_version = VALUES(installed_version), "+
		"enabled_at = VALUES(enabled_at), disabled_at = VALUES(disabled_at), data_exported_at = VALUES(data_exported_at), "+
		"data_purged_at = VALUES(data_purged_at), updated_by = VALUES(updated_by), updated_at = VALUES(updated_at)",
		s.Key, s.Enabled, written, s.Version, s.EnabledAt, s.DisabledAt, s.ExportedAt, s.PurgedAt, author, s.UpdatedAt, s.UpdatedAt)
	if err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{Record: &change.Ref{Type: recordType, ID: recordID(s.Key)}, Type: event, Payload: payload, Changes: changes})
}

func (v *View) current() *state {
	kept := &state{Key: v.Key, Version: v.Version, neverStored: true}
	if v.state != nil {
		copied := *v.state
		kept = &copied
	}
	kept.UpdatedAt = clock.Now()
	return kept
}
