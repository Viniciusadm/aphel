package storage

import (
	"context"
	"io"
	"strings"
	"time"

	"aphel/fault"
)

const (
	Local = "local"
	S3    = "s3"
)

type Storage interface {
	Put(ctx context.Context, key string, content io.Reader, size int64) error
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	DeletePrefix(ctx context.Context, prefix string) (int, error)
	SignedURL(ctx context.Context, key string, lifetime time.Duration) (string, error)
}

const UnknownSize = -1

func New(settings Settings, secret *string) (Storage, error) {
	if settings.Driver == S3 {
		return newBucket(settings, secret)
	}
	return newDirectory(settings.Path)
}

func checkKey(key string) error {
	for part := range strings.SplitSeq(key, "/") {
		if part == "" || part == "." || part == ".." || strings.ContainsFunc(part, unsafe) {
			return fault.New(fault.Internal, "", "invalid storage key")
		}
	}
	return nil
}

func unsafe(letter rune) bool {
	return letter < 0x20 || letter > 0x7e || strings.ContainsRune("\\{}^%`[]\"<>~#|*?:", letter)
}

func missing() error { return fault.New(fault.NotFound, "", "file content was not found") }

func failed(err error) error {
	return &fault.Error{Kind: fault.Internal, Message: "file storage failed: " + err.Error(), Cause: err}
}
