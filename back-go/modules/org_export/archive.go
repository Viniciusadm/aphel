package org_export

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"os"

	"aphel/payload"
)

const privateFile = 0o600

type entry struct {
	Path     string  `json:"path"`
	Kind     string  `json:"kind"`
	Name     *string `json:"name,omitempty"`
	Count    uint64  `json:"count"`
	Bytes    uint64  `json:"bytes"`
	Checksum string  `json:"sha256"`
}

type digest struct {
	hash.Hash
	size uint64
}

func newDigest() *digest { return &digest{Hash: sha256.New()} }

func (d *digest) Write(content []byte) (int, error) {
	written, err := d.Hash.Write(content)
	d.size += uint64(written)
	return written, err
}

func (d *digest) text() string { return hex.EncodeToString(d.Sum(nil)) }

type archive struct {
	file    *os.File
	zipped  *zip.Writer
	entries []entry
	current entry
	content io.Writer
	digest  *digest
}

func newArchive(path string) (*archive, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, privateFile)
	if err != nil {
		return nil, err
	}
	return &archive{file: file, zipped: zip.NewWriter(file)}, nil
}

func header(path string, method uint16) *zip.FileHeader {
	declared := &zip.FileHeader{Name: path, Method: method}
	declared.SetMode(privateFile)
	return declared
}

func (a *archive) start(path, kind, name string) error {
	method := zip.Deflate
	if kind == blobEntry {
		method = zip.Store
	}
	content, err := a.zipped.CreateHeader(header(path, method))
	if err != nil {
		return err
	}
	a.current = entry{Path: path, Kind: kind}
	if name != "" {
		a.current.Name = &name
	}
	a.digest = newDigest()
	a.content = io.MultiWriter(content, a.digest)
	return nil
}

func (a *archive) line(value any) error {
	written, err := payload.Encode(value)
	if err != nil {
		return err
	}
	a.current.Count++
	_, err = a.content.Write(append(written, '\n'))
	return err
}

func (a *archive) end() uint64 {
	a.current.Bytes, a.current.Checksum = a.digest.size, a.digest.text()
	a.entries = append(a.entries, a.current)
	return a.current.Count
}

func (a *archive) add(path, kind string, count int, value any) error {
	if err := a.start(path, kind, ""); err != nil {
		return err
	}
	written, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if _, err := a.content.Write(written); err != nil {
		return err
	}
	a.current.Count = uint64(count)
	a.end()
	return nil
}

func (a *archive) finish(manifest any) error {
	written, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	content, err := a.zipped.CreateHeader(header(manifestFile, zip.Deflate))
	if err != nil {
		return err
	}
	if _, err := content.Write(written); err != nil {
		return err
	}
	if err := a.zipped.Close(); err != nil {
		return err
	}
	return a.file.Sync()
}

func (a *archive) close() error { return a.file.Close() }

func temporary(pattern string) (path string, remove func(), err error) {
	file, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", nil, err
	}
	return file.Name(), func() { os.Remove(file.Name()) }, file.Close()
}

func checksum(path string) (size int64, sum string, err error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	read := newDigest()
	size, err = io.Copy(read, file)
	return size, read.text(), err
}

func absent(err error) bool { return errors.Is(err, os.ErrNotExist) }
