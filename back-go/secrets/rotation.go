package secrets

import (
	"context"

	"aphel/database"
)

const rotationBatch = 200

type Rotation struct {
	Rotated int64
	Current int64
}

type storedSecret struct {
	id     string
	key    Key
	sealed Sealed
}

func Rotate(ctx context.Context, db *database.DB) (Rotation, error) {
	var report Rotation
	ring, err := Installed()
	if err != nil {
		return report, err
	}
	current, ok := ring.CurrentKeyID()
	if !ok {
		return report, failure(ErrKeyMissing)
	}
	for _, kept := range []vault{organizationSecrets, installationSecrets} {
		rotated, err := kept.rotate(ctx, db, current)
		report.Rotated += rotated
		if err != nil {
			return report, err
		}
	}
	total, err := database.First(ctx, db, database.Value[int64], "SELECT (SELECT COUNT(*) FROM secrets) + (SELECT COUNT(*) FROM installation_secrets)")
	if err != nil {
		return report, err
	}
	report.Current = *total
	return report, nil
}

func (v vault) rotate(ctx context.Context, db *database.DB, current string) (rotated int64, err error) {
	for {
		batch, err := database.All(ctx, db, func(row database.Row) (found storedSecret, err error) {
			targets := append([]any{&found.id, &found.key.OwnerType, &found.key.OwnerID, &found.key.Name}, found.sealed.Targets()...)
			return found, row.Scan(targets...)
		}, "SELECT id, owner_type, owner_id, name, key_id, nonce, ciphertext FROM "+v.table+" WHERE key_id <> ? ORDER BY id LIMIT ?", current, rotationBatch)
		if err != nil || len(batch) == 0 {
			return rotated, err
		}
		for _, stored := range batch {
			if err := v.reseal(ctx, db, stored); err != nil {
				return rotated, err
			}
			rotated++
		}
	}
}

func (v vault) reseal(ctx context.Context, db *database.DB, stored storedSecret) error {
	aad := string(v.context(stored.key))
	text, err := DecryptText(stored.sealed, aad)
	if err != nil {
		return err
	}
	sealed, err := EncryptText(text, aad)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE "+v.table+" SET key_id = ?, nonce = ?, ciphertext = ? WHERE id = ? AND key_id = ?",
		sealed.KeyID, sealed.Nonce, sealed.Ciphertext, stored.id, stored.sealed.KeyID)
	return err
}
