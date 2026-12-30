package org_export

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path"
	"strings"

	"aphel/fault"
)

const (
	mostEntries      = 500_000
	largestEntry     = 4 << 30
	largestDocument  = 256 << 20
	largestExpansion = 64 << 30
	longestLine      = 64 << 20
)

type row map[string]any

type reader struct {
	zipped *zip.ReadCloser
	files  map[string]*zip.File
}

func refused(format string, arguments ...any) error {
	return fault.Newf(fault.Validation, codeInvalid, format, arguments...)
}

func openArchive(location string) (*reader, error) {
	zipped, err := zip.OpenReader(location)
	if err != nil && absent(err) {
		return nil, fault.Newf(fault.Configuration, "", "cannot read %s: %s", location, err)
	}
	if err != nil {
		return nil, refused("the file is not a valid zip: %s", err)
	}
	opened := &reader{zipped: zipped, files: map[string]*zip.File{}}
	if err := opened.index(); err != nil {
		zipped.Close()
		return nil, err
	}
	return opened, nil
}

func (r *reader) index() error {
	if len(r.zipped.File) > mostEntries {
		return refused("the zip has more than %d entries", mostEntries)
	}
	total := uint64(0)
	for _, file := range r.zipped.File {
		if file.FileInfo().IsDir() {
			continue
		}
		name := strings.ReplaceAll(file.Name, `\`, "/")
		if clean := path.Clean(name); name == "" || path.IsAbs(name) || clean == ".." || strings.HasPrefix(clean, "../") {
			return refused("the zip has an unsafe entry path")
		}
		if file.UncompressedSize64 > largestEntry {
			return refused("%s is too large", name)
		}
		if total += file.UncompressedSize64; total > largestExpansion {
			return refused("the zip expands to more than the allowed total size")
		}
		r.files[name] = file
	}
	return nil
}

func (r *reader) close() { r.zipped.Close() }

func unreadable(name string, err error) error { return refused("cannot read %s: %s", name, err) }

func (r *reader) open(name string) (io.ReadCloser, error) {
	file := r.files[name]
	if file == nil {
		return nil, refused("%s is missing from the archive", name)
	}
	content, err := file.Open()
	if err != nil {
		return nil, unreadable(name, err)
	}
	return content, nil
}

func (r *reader) document(name string, target any) error {
	content, err := r.open(name)
	if err != nil {
		return err
	}
	defer content.Close()
	if r.files[name].UncompressedSize64 > largestDocument {
		return refused("%s is too large", name)
	}
	if err := decode(content, target); err != nil {
		return refused("%s is not valid JSON: %s", name, err)
	}
	return nil
}

func decode(content io.Reader, target any) error {
	decoder := json.NewDecoder(content)
	decoder.UseNumber()
	return decoder.Decode(target)
}

func (r *reader) lines(name string, visit func(line []byte) error) error {
	if r.files[name] == nil {
		return nil
	}
	content, err := r.open(name)
	if err != nil {
		return err
	}
	defer content.Close()
	scanner := bufio.NewScanner(content)
	scanner.Buffer(nil, longestLine)
	number := 0
	for scanner.Scan() {
		number++
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		if line[0] != '{' || !json.Valid(line) {
			return refused("%s line %d is not a JSON object", name, number)
		}
		if err := visit(line); err != nil {
			return err
		}
	}
	if errors.Is(scanner.Err(), bufio.ErrTooLong) {
		return refused("%s line %d is too long", name, number+1)
	}
	if err := scanner.Err(); err != nil {
		return unreadable(name, err)
	}
	return nil
}

func (r *reader) rows(name string, visit func(row) error) error {
	return r.lines(name, func(line []byte) error {
		read := row{}
		if err := decode(bytes.NewReader(line), &read); err != nil {
			return unreadable(name, err)
		}
		return visit(read)
	})
}

func (r *reader) verify(entries []entry) error {
	for _, known := range entries {
		content, err := r.open(known.Path)
		if err != nil {
			return err
		}
		read := newDigest()
		_, err = io.Copy(read, content)
		content.Close()
		if err != nil {
			return unreadable(known.Path, err)
		}
		if read.text() != known.Checksum || read.size != known.Bytes {
			return refused("%s does not match the checksum of the manifest", known.Path)
		}
	}
	return nil
}

func (r *reader) manifest() (*manifest, error) {
	var content json.RawMessage
	if err := r.document(manifestFile, &content); err != nil {
		return nil, err
	}
	read := &manifest{}
	if err := json.Unmarshal(content, read); err != nil {
		return nil, refused("invalid manifest: %s", err)
	}
	if read.Format != format {
		return nil, refused("%s is not an Aphel organization export", read.Format)
	}
	if read.FormatVersion > formatVersion {
		return nil, refused("format version %d is newer than this Aphel supports (%d); upgrade Aphel first", read.FormatVersion, formatVersion)
	}
	return read, r.verify(read.Entries)
}

func (r *reader) members() (members []member, err error) {
	err = r.lines(membersFile, func(line []byte) error {
		var read member
		if err := json.Unmarshal(line, &read); err != nil {
			return refused("invalid member: %s", err)
		}
		members = append(members, read)
		return nil
	})
	return members, err
}

func (r *reader) keys() (map[configKind]map[string]string, error) {
	var written map[string]any
	if err := r.document(keysFile, &written); err != nil {
		return nil, err
	}
	found := map[configKind]map[string]string{}
	for kind, items := range written {
		listed, _ := items.(map[string]any)
		found[configKind(kind)] = map[string]string{}
		for id, key := range listed {
			if key, ok := key.(string); ok {
				found[configKind(kind)][id] = key
			}
		}
	}
	return found, nil
}

func inspect(location string) (*manifest, error) {
	opened, err := openArchive(location)
	if err != nil {
		return nil, err
	}
	defer opened.close()
	return opened.manifest()
}
