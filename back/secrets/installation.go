package secrets

import (
	"context"

	"aphel/database"
)

func RevealInstallation(ctx context.Context, db *database.DB, key Key) (*string, error) {
	sealed, err := database.First(ctx, db, func(row database.Row) (found Sealed, err error) {
		return found, row.Scan(found.Targets()...)
	}, "SELECT key_id, nonce, ciphertext FROM installation_secrets WHERE owner_type = ? AND owner_id = ? AND name = ?", key.OwnerType, key.OwnerID, key.Name)
	if err != nil || sealed == nil {
		return nil, err
	}
	text, err := DecryptText(*sealed, string(installationSecrets.context(key)))
	if err != nil {
		return nil, err
	}
	return &text, nil
}

func StoreInstallationIfAbsent(ctx context.Context, db *database.DB, key Key, value string) (bool, error) {
	return insertOnce(ctx, db, installationSecrets, key, value)
}
