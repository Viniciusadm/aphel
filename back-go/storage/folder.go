package storage

import (
	"context"
	"io"
	"strings"
	"time"
)

type folder struct {
	Storage
	name string
}

func Within(name string, whole Storage) Storage { return folder{whole, name} }

func (f folder) Put(ctx context.Context, key string, content io.Reader, size int64) error {
	return f.Storage.Put(ctx, f.name+"/"+key, content, size)
}

func (f folder) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	return f.Storage.Open(ctx, f.name+"/"+key)
}

func (f folder) Delete(ctx context.Context, key string) error {
	return f.Storage.Delete(ctx, f.name+"/"+key)
}

func (f folder) DeletePrefix(ctx context.Context, prefix string) (int, error) {
	return f.Storage.DeletePrefix(ctx, strings.TrimSuffix(f.name+"/"+strings.Trim(prefix, "/"), "/"))
}

func (f folder) SignedURL(ctx context.Context, key string, lifetime time.Duration) (string, error) {
	return f.Storage.SignedURL(ctx, f.name+"/"+key, lifetime)
}
