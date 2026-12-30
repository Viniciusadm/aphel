package storage

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"time"

	"aphel/clock"
	"aphel/fault"
)

const (
	folderMode = 0o755
	fileMode   = 0o644

	createAttempts = 3
)

type directory struct{ root *os.Root }

func newDirectory(location string) (Storage, error) {
	if err := os.MkdirAll(location, folderMode); err != nil {
		return nil, fault.Newf(fault.Configuration, "", "cannot create storage directory %s: %v", location, err)
	}
	root, err := os.OpenRoot(location)
	if err != nil {
		return nil, fault.Newf(fault.Configuration, "", "invalid storage directory %s: %v", location, err)
	}
	return directory{root}, nil
}

func (d directory) Put(ctx context.Context, key string, content io.Reader, _ int64) error {
	if err := checkKey(key); err != nil {
		return err
	}
	temporary := key + "#" + clock.NewID()
	err := d.write(temporary, content)
	if err == nil {
		err = d.root.Rename(temporary, key)
	}
	if err != nil {
		d.root.Remove(temporary)
		return kept(err)
	}
	return nil
}

func (d directory) write(name string, content io.Reader) error {
	file, err := d.create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, content)
	return errors.Join(err, file.Close())
}

func (d directory) create(name string) (*os.File, error) {
	for attempt := 1; ; attempt++ {
		if err := d.root.MkdirAll(path.Dir(name), folderMode); err != nil {
			return nil, err
		}
		file, err := d.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fileMode)
		if attempt == createAttempts || !errors.Is(err, fs.ErrNotExist) {
			return file, err
		}
	}
}

func kept(err error) error {
	var known *fault.Error
	if errors.As(err, &known) {
		return known
	}
	return failed(err)
}

func (d directory) Open(_ context.Context, key string) (io.ReadCloser, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	file, err := d.root.Open(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, missing()
	}
	if err != nil {
		return nil, failed(err)
	}
	return file, nil
}

func (d directory) Delete(_ context.Context, key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	if err := d.root.Remove(key); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return failed(err)
	}
	for folder := path.Dir(key); folder != "."; folder = path.Dir(folder) {
		if d.root.Remove(folder) != nil {
			return nil
		}
	}
	return nil
}

func (d directory) DeletePrefix(_ context.Context, prefix string) (int, error) {
	if err := checkKey(prefix); err != nil {
		return 0, err
	}
	count := 0
	err := fs.WalkDir(d.root.FS(), prefix, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			count++
		}
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err == nil {
		err = d.root.RemoveAll(prefix)
	}
	if err != nil {
		return 0, failed(err)
	}
	return count, nil
}

func (d directory) SignedURL(context.Context, string, time.Duration) (string, error) { return "", nil }
