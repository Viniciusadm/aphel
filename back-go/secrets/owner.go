package secrets

import (
	"context"

	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

func Configured(ctx context.Context, ownerType string, ownerIDs ...string) ([]Key, error) {
	if len(ownerIDs) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, func(row database.Row) (found Key, err error) {
		return found, row.Scan(&found.OwnerType, &found.OwnerID, &found.Name)
	}, database.NewStatement("SELECT owner_type, owner_id, name FROM secrets WHERE owner_type = ? AND owner_id IN ", ownerType).
		AddList(ownerIDs).Add(" ORDER BY owner_id, name"))
}

func RemoveOwner(ctx context.Context, tx *database.Tx, ownerType, ownerID string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM secrets WHERE owner_type = ? AND owner_id = ?", ownerType, ownerID)
	return err
}

func StoreIfAbsent(ctx context.Context, key Key, value string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return insertOnce(ctx, db, organizationSecrets, key, value)
}

type vault struct {
	table   string
	context func(Key) []byte
}

var (
	organizationSecrets = vault{"secrets", Key.context}
	installationSecrets = vault{"installation_secrets", func(key Key) []byte {
		return []byte("aphel:installation-secret:" + key.OwnerType + ":" + key.OwnerID + ":" + key.Name)
	}}
)

func insertOnce(ctx context.Context, db *database.DB, kept vault, key Key, value string) (bool, error) {
	if len(value) > longestSecret {
		return false, fault.Newf(fault.Validation, "", "secret must have at most %d bytes", longestSecret)
	}
	sealed, err := EncryptText(value, string(kept.context(key)))
	if err != nil {
		return false, err
	}
	now := clock.Now()
	added, err := database.Exec(ctx, db, "INSERT IGNORE INTO "+kept.table+" (id, owner_type, owner_id, name, key_id, nonce, ciphertext, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		clock.NewID(), key.OwnerType, key.OwnerID, key.Name, sealed.KeyID, sealed.Nonce, sealed.Ciphertext, now, now)
	return added > 0, err
}
