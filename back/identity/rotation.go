package identity

import (
	"context"

	"aphel/database"
	"aphel/secrets"
)

const rotationBatch = 200

type sealedFactor struct {
	userID string
	sealed secrets.Sealed
}

func RotateFactors(ctx context.Context, db *database.DB) (rotated int64, err error) {
	ring, err := secrets.Installed()
	if err != nil {
		return 0, err
	}
	current, _ := ring.CurrentKeyID()
	for {
		batch, err := database.All(ctx, db, func(row database.Row) (found sealedFactor, err error) {
			return found, row.Scan(append([]any{&found.userID}, found.sealed.Targets()...)...)
		}, "SELECT user_id, key_id, nonce, ciphertext FROM user_two_factor WHERE key_id <> ? ORDER BY user_id LIMIT ?", current, rotationBatch)
		if err != nil || len(batch) == 0 {
			return rotated, err
		}
		for _, one := range batch {
			text, err := secrets.DecryptText(one.sealed, secretContext(one.userID))
			if err != nil {
				return rotated, err
			}
			sealed, err := secrets.EncryptText(text, secretContext(one.userID))
			if err != nil {
				return rotated, err
			}
			_, err = database.Exec(ctx, db, "UPDATE user_two_factor SET key_id = ?, nonce = ?, ciphertext = ? WHERE user_id = ? AND key_id = ?",
				sealed.KeyID, sealed.Nonce, sealed.Ciphertext, one.userID, one.sealed.KeyID)
			if err != nil {
				return rotated, err
			}
			rotated++
		}
	}
}
