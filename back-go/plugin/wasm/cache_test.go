package wasm

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func cachedFiles(t *testing.T, directory string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(directory, "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestDiskCacheKeepsCompiledPluginsAndDropsOldOnes(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "cache")
	code, err := os.ReadFile("testdata/guest.wasm")
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := NewRuntime(t.Context(), DiskCache(directory))
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close(t.Context())
	if _, err := runtime.Compile(t.Context(), code); err != nil {
		t.Fatal(err)
	}
	kept := cachedFiles(t, directory)
	if len(kept) == 0 {
		t.Fatal("nothing was cached")
	}
	DiskCache(directory)
	if len(cachedFiles(t, directory)) != len(kept) {
		t.Fatal("recent files were removed")
	}
	old := time.Now().Add(-2 * cacheLifetime)
	for _, path := range kept {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	DiskCache(directory)
	if left := cachedFiles(t, directory); len(left) != 0 {
		t.Fatalf("old files stayed: %v", left)
	}
}

func TestDiskCacheWithoutAWritableDirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if DiskCache(filepath.Join(file, "cache")) != nil {
		t.Fatal("expected to keep the plugins in memory")
	}
}
