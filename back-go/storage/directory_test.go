package storage

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aphel/fault"
)

func TestDirectory(t *testing.T) {
	ctx := context.Background()
	folder := filepath.Join(t.TempDir(), "new", "folder")
	kept, err := New(Settings{Driver: Local, Path: folder}, nil)
	if err != nil {
		t.Fatal(err)
	}
	put := func(key, content string) error {
		return kept.Put(ctx, key, strings.NewReader(content), int64(len(content)))
	}
	for _, key := range []string{"../out", "/etc/x", "a/../../b", ""} {
		if put(key, "x") == nil {
			t.Errorf("key %q was accepted", key)
		}
	}
	if err := put("2026/01/a", "first"); err != nil {
		t.Fatal(err)
	}
	if err := put("2026/01/a", "second"); err != nil {
		t.Fatal(err)
	}
	content, err := kept.Open(ctx, "2026/01/a")
	if err != nil {
		t.Fatal(err)
	}
	read, err := io.ReadAll(content)
	content.Close()
	if err != nil || string(read) != "second" {
		t.Errorf("%q %v", read, err)
	}
	if err := kept.Delete(ctx, "2026/01/a"); err != nil {
		t.Fatal(err)
	}
	if err := kept.Delete(ctx, "2026/01/a"); err != nil {
		t.Errorf("deleting twice: %v", err)
	}
	if _, err := kept.Open(ctx, "2026/01/a"); fault.From(err).Kind != fault.NotFound {
		t.Errorf("%v", err)
	}
	if err := put("tenant/x/y", "z"); err != nil {
		t.Fatal(err)
	}
	if _, err := kept.DeletePrefix(ctx, "tenant"); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(folder); err != nil || len(left) != 0 {
		t.Errorf("%v %v", left, err)
	}
	scoped := Within("acme", kept)
	if err := scoped.Put(ctx, "a/b", strings.NewReader("x"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folder, "acme", "a", "b")); err != nil {
		t.Error(err)
	}
	if removed, err := scoped.DeletePrefix(ctx, ""); err != nil || removed != 1 {
		t.Errorf("%d %v", removed, err)
	}
	if err := Probe(ctx, Settings{Driver: Local, Path: folder}, nil); err != nil {
		t.Error(err)
	}
}
