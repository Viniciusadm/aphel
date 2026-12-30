package migrate

import (
	"crypto/sha512"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
)

//go:embed kernel/*.sql
var kernelScripts embed.FS

var Kernel = mustRead(kernelScripts, "kernel")

type Script struct {
	Version     int64
	Description string
	SQL         string
}

func (s Script) checksum() []byte {
	sum := sha512.Sum384([]byte(s.SQL))
	return sum[:]
}

func mustRead(files fs.FS, folder string) []Script {
	scripts, err := Read(files, folder)
	if err != nil {
		panic(err)
	}
	return scripts
}

func Read(files fs.FS, folder string) ([]Script, error) {
	names, err := fs.Glob(files, path.Join(folder, "*.sql"))
	if err != nil {
		return nil, err
	}
	var scripts []Script
	for _, name := range names {
		number, description, split := strings.Cut(strings.TrimSuffix(path.Base(name), ".sql"), "_")
		version, err := strconv.ParseInt(number, 10, 64)
		if err != nil || !split {
			return nil, fmt.Errorf("migration %s must be named <version>_<description>.sql", name)
		}
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		scripts = append(scripts, Script{version, strings.ReplaceAll(description, "_", " "), string(content)})
	}
	slices.SortFunc(scripts, func(a, b Script) int { return int(a.Version - b.Version) })
	return scripts, nil
}
