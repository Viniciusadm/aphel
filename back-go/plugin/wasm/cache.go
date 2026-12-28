package wasm

import (
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/tetratelabs/wazero"
)

const cacheLifetime = 60 * 24 * time.Hour

func DiskCache(directory string) wazero.CompilationCache {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		slog.Warn("compiled plugins are kept only in memory", "error", err)
		return nil
	}
	discardOld(directory, time.Now().Add(-cacheLifetime))
	cache, err := wazero.NewCompilationCacheWithDir(directory)
	if err != nil {
		slog.Warn("compiled plugins are kept only in memory", "error", err)
		return nil
	}
	return cache
}

func discardOld(directory string, before time.Time) {
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		if known, err := entry.Info(); err == nil && known.ModTime().Before(before) {
			return os.Remove(path)
		}
		return nil
	})
	if err != nil {
		slog.Warn("old compiled plugins were not removed", "error", err)
	}
}
