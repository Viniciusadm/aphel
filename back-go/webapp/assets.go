package webapp

import (
	"cmp"
	"embed"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	DirectoryVariable = "WEB_DIST"

	indexFile    = "index.html"
	workerFile   = "sw.js"
	manifestFile = "manifest.webmanifest"
	notFoundDocs = "docs/404.html"
	unknownType  = "application/octet-stream"
	textHTML     = "text/html; charset=utf-8"

	kept    = "public, max-age=31536000, immutable"
	checked = "no-cache"
)

//go:embed all:dist
var embedded embed.FS

var (
	islandShape = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)

	assets = sync.OnceValue(func() fs.FS {
		if directory := os.Getenv(DirectoryVariable); directory != "" {
			return os.DirFS(directory)
		}
		built, err := fs.Sub(embedded, "dist")
		if err != nil {
			panic(err)
		}
		return built
	})

	contentTypes = map[string]string{
		"avif": "image/avif", "css": "text/css", "csv": "text/csv", "eot": "application/vnd.ms-fontobject", "gif": "image/gif",
		"html": "text/html", "ico": "image/x-icon", "jpeg": "image/jpeg", "jpg": "image/jpeg", "js": "text/javascript",
		"json": "application/json", "jxl": "image/jxl", "map": "text/plain", "md": "text/markdown", "mjs": "application/javascript",
		"mp4": "video/mp4", "otf": "application/font-sfnt", "pdf": "application/pdf", "png": "image/png", "svg": "image/svg+xml",
		"ttf": "font/ttf", "txt": "text/plain", "wasm": "application/wasm", "webm": "video/webm", "webmanifest": "application/manifest+json",
		"webp": "image/webp", "woff": "application/font-woff", "woff2": "font/woff2", "xml": "text/xml", "xsl": "text/xml", "zip": "application/zip",
	}
	pageExtensions = []string{
		"js", "mjs", "css", "map", "png", "jpg", "jpeg", "gif", "svg", "webp", "avif", "ico", "woff", "woff2", "ttf", "otf", "json",
		"txt", "xml", "webmanifest", "wasm", "html", "pdf", "zip", "csv", "xlsx",
	}
)

func extensionOf(name string) string {
	return strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
}

func looksLikeFile(name string) bool { return slices.Contains(pageExtensions, extensionOf(name)) }

func typeOf(name string) string {
	if name == workerFile {
		return "text/javascript; charset=utf-8"
	}
	return cmp.Or(contentTypes[extensionOf(name)], unknownType)
}

func cacheOf(name string) string {
	if strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, "docs/_astro/") {
		return kept
	}
	return checked
}

func sendFile(w http.ResponseWriter, name string, status int) bool {
	file, err := assets().Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	information, err := file.Stat()
	if err != nil || information.IsDir() {
		return false
	}
	if name == workerFile {
		w.Header().Set("Service-Worker-Allowed", "/")
	}
	describe(w, typeOf(name), cacheOf(name), information.Size())
	w.WriteHeader(status)
	io.Copy(w, file)
	return true
}

func describe(w http.ResponseWriter, kind, cached string, size int64) {
	header := w.Header()
	header.Set("Content-Type", kind)
	header.Set("Cache-Control", cached)
	header.Set("Content-Length", strconv.FormatInt(size, 10))
}

func send(w http.ResponseWriter, kind, content string) {
	describe(w, kind, checked, int64(len(content)))
	io.WriteString(w, content)
}

func Island(owner, name string) (script string, found bool) {
	if !islandShape.MatchString(owner) || !islandShape.MatchString(name) {
		return "", false
	}
	file := "islands/" + owner + "/" + name + ".js"
	if _, err := fs.Stat(assets(), file); err != nil {
		return "", false
	}
	return `export { default } from "` + reserved + "/" + file + "\";\n", true
}
