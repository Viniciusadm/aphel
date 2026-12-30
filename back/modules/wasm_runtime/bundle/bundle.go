package bundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/modules/wasm_runtime/manifest"
)

const (
	ManifestFile = "plugin.toml"
	BackendFile  = "backend.wasm"
	PublicIndex  = "index.html"
	LargestBytes = 50 << 20

	CodeInvalid = "plugin_package_invalid"

	mostFiles   = 500
	longestPath = 255
)

type File struct {
	Path        string
	ContentType string
	Content     []byte
}

type Package struct {
	Manifest *manifest.Manifest
	Checksum string
	Files    []File
}

func (p *Package) File(name string) *File {
	at := slices.IndexFunc(p.Files, func(file File) bool { return file.Path == name })
	if at < 0 {
		return nil
	}
	return &p.Files[at]
}

func (p *Package) Backend() *File { return p.File(BackendFile) }

var contentTypes = map[string]string{
	"js": "text/javascript; charset=utf-8", "mjs": "text/javascript; charset=utf-8", "css": "text/css; charset=utf-8",
	"json": "application/json", "wasm": "application/wasm", "html": "text/html; charset=utf-8", "svg": "image/svg+xml",
	"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "webp": "image/webp", "ico": "image/x-icon",
	"txt": "text/plain; charset=utf-8", "woff2": "font/woff2", "toml": "text/plain; charset=utf-8",
}

func ContentType(name string) string {
	if known := contentTypes[strings.TrimPrefix(path.Ext(name), ".")]; known != "" {
		return known
	}
	return "application/octet-stream"
}

func invalid(message string) error { return fault.New(fault.Validation, CodeInvalid, message) }

func Safe(name string) bool {
	return name != "" && len(name) <= longestPath && !strings.HasPrefix(name, "/") && !strings.Contains(name, `\`) &&
		!slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool { return part == "" || part == "." || part == ".." })
}

func Checksum(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func Read(content []byte) (*Package, error) {
	files, err := packaged.Unpack(content)
	if err != nil {
		return nil, err
	}
	read := &Package{Checksum: Checksum(content), Files: files}
	written := read.File(ManifestFile)
	if written == nil {
		return nil, fault.New(fault.Validation, manifest.CodeInvalid, "the package has no plugin.toml")
	}
	if !utf8.Valid(written.Content) {
		return nil, fault.New(fault.Validation, manifest.CodeInvalid, "plugin.toml is not UTF-8")
	}
	if read.Manifest, err = manifest.Parse(string(written.Content)); err != nil {
		return nil, err
	}
	return read, read.checkWeb()
}

type Archive struct {
	Name    string
	Largest int
	Size    string
	Files   int
	Refuse  func(message string) error
	Strict  bool
}

var packaged = &Archive{Name: "package", Largest: LargestBytes, Size: "50 MB", Files: mostFiles, Refuse: invalid, Strict: true}

func (a *Archive) Unpack(content []byte) ([]File, error) {
	if len(content) > a.Largest {
		return nil, a.Refuse("the " + a.Name + " is larger than " + a.Size)
	}
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, a.Refuse("the " + a.Name + " is not a valid zip file")
	}
	if len(archive.File) > a.Files {
		return nil, a.Refuse("the " + a.Name + " has too many files")
	}
	var files []File
	remaining := a.Largest
	for _, entry := range archive.File {
		if strings.HasSuffix(entry.Name, "/") {
			continue
		}
		name := entry.Name
		for strings.HasPrefix(name, "./") {
			name = strings.TrimPrefix(name, "./")
		}
		if !utf8.ValidString(name) {
			return nil, a.Refuse("the " + a.Name + " has an entry with an invalid name")
		}
		if a.Strict && !Safe(name) {
			return nil, a.Refuse("the " + a.Name + " has an unsafe path: " + name)
		}
		unpacked, err := inflate(entry, int64(remaining)+1)
		if err != nil {
			return nil, a.Refuse("could not read " + name)
		}
		if remaining -= len(unpacked); remaining < 0 {
			return nil, a.Refuse("the unpacked " + a.Name + " is larger than " + a.Size)
		}
		files = append(files, File{Path: name, ContentType: ContentType(name), Content: unpacked})
	}
	return files, nil
}

func inflate(entry *zip.File, most int64) ([]byte, error) {
	reader, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(io.LimitReader(reader, most))
}

func (p *Package) checkWeb() error {
	web := p.Manifest.Web
	if web == nil {
		return nil
	}
	if p.File(web.Entry) == nil {
		return invalid("the web entry " + web.Entry + " is missing")
	}
	if web.Public == nil {
		return nil
	}
	index := strings.TrimRight(*web.Public, "/") + "/" + PublicIndex
	if !strings.HasPrefix(*web.Public, "web/") || p.File(index) == nil {
		return invalid("the public web app needs " + index + ", inside web/")
	}
	return nil
}
