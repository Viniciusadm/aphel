package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/organization"
	"aphel/text"
)

const (
	storedName = 255
	storedType = 127
)

func Put(ctx context.Context, name, kind string, content []byte) (*File, error) {
	sum := sha256.Sum256(content)
	return PutFrom(ctx, name, kind, bytes.NewReader(content), int64(len(content)), hex.EncodeToString(sum[:]))
}

func PutFrom(ctx context.Context, name, kind string, content io.Reader, size int64, checksum string) (*File, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	file := &File{
		ID: clock.NewID(), Name: text.Cut(name, storedName), Type: text.Cut(kind, storedType), Size: size,
		Checksum: checksum, CreatedAt: clock.Moment{Time: clock.Now()},
	}
	file.StorageKey = StorageKey(file.ID, file.CreatedAt.Time)
	if !scope.IsSystem() {
		file.UploadedBy = &User{ID: scope.UserID}
	}
	kept, err := organization.Storage(ctx)
	if err != nil {
		return nil, err
	}
	return file, kept.Put(ctx, file.StorageKey, content, size)
}

func Register(ctx context.Context, tx *database.Tx, file *File) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO files (id, storage_key, original_name, mime_type, size, checksum, uploaded_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		file.ID, file.StorageKey, file.Name, file.Type, file.Size, file.Checksum, file.UploadedBy.key(), file.CreatedAt)
	return err
}

func Discard(ctx context.Context, kept ...*File) {
	keys := make([]string, 0, len(kept))
	for _, file := range kept {
		keys = append(keys, file.StorageKey)
	}
	discard(ctx, keys...)
}

func (f *File) Read(ctx context.Context) ([]byte, error) {
	content, err := f.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer content.Close()
	return io.ReadAll(content)
}

func TidyName(name string) string { return tidyName(name) }
