package files

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

const isolated = "default-src 'none'; sandbox"

func (f *File) Serve(w http.ResponseWriter, r *http.Request) error {
	content, err := f.Open(r.Context())
	if err != nil {
		return err
	}
	defer content.Close()
	header := w.Header()
	header.Set("Content-Disposition", Disposition(f.Name))
	header.Set("Cache-Control", "private, no-store")
	Stream(w, r, f.Type, f.Size, content)
	return nil
}

func Stream(w http.ResponseWriter, r *http.Request, kind string, size int64, content io.Reader) {
	header := w.Header()
	header.Set("Content-Type", kind)
	header.Set("Content-Length", strconv.FormatInt(size, 10))
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", isolated)
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	if _, err := io.Copy(w, content); err != nil {
		slog.DebugContext(r.Context(), "a download was interrupted", "error", err)
	}
}

func Disposition(name string) string {
	fallback := strings.Map(func(letter rune) rune {
		if letter < ' ' || letter > '~' || strings.ContainsRune(`"\%;`, letter) {
			return '_'
		}
		return letter
	}, name)
	return `attachment; filename="` + fallback + `"; filename*=UTF-8''` + escaped(name)
}

func escaped(name string) string {
	var written strings.Builder
	for _, letter := range []byte(name) {
		if letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z' || letter >= '0' && letter <= '9' || strings.IndexByte("!#$&+-.^_`|~", letter) >= 0 {
			written.WriteByte(letter)
			continue
		}
		fmt.Fprintf(&written, "%%%02X", letter)
	}
	return written.String()
}
