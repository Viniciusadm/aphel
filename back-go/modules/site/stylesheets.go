package site

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"aphel/modules/site/styles"
	"aphel/tenant"
)

const (
	publicBase    = "/_aphel/site"
	keptSheets    = 32
	immutable     = "public, max-age=31536000, immutable"
	shortLived    = "public, max-age=60"
	hourly        = "public, max-age=3600"
	daily         = "public, max-age=86400"
	privateAnswer = "private, no-store"
	sheetType     = "text/css; charset=utf-8"
	scriptType    = "text/javascript; charset=utf-8"
)

type sheet struct{ hash, css string }

type sheetCache struct {
	lock sync.Mutex
	kept []sheet
}

var (
	sheets      = tenant.NewLocal(func() *sheetCache { return new(sheetCache) })
	frameSheet  = sync.OnceValue(func() string { return publicBase + "/frame.css?v=" + sheetHash(themeFile("frame.css")) })
	blocksSheet = sync.OnceValue(func() string { return publicBase + "/blocks.css?v=" + sheetHash(themeFile("blocks/blocks.css")) })
)

func sheetHash(css string) string {
	digest := sha256.Sum256([]byte(css))
	return hex.EncodeToString(digest[:8])
}

func pluginSheet(owner, css string) string {
	return publicBase + "/plugins/" + owner + ".css?v=" + sheetHash(css)
}

func keepSheet(ctx context.Context, css string) (string, error) {
	hash := sheetHash(css)
	cache, err := sheets.In(ctx)
	if err != nil {
		return "", err
	}
	cache.lock.Lock()
	defer cache.lock.Unlock()
	if !slices.ContainsFunc(cache.kept, func(known sheet) bool { return known.hash == hash }) {
		cache.kept = append(cache.kept, sheet{hash, css})
		cache.kept = cache.kept[max(0, len(cache.kept)-keptSheets):]
	}
	return publicBase + "/styles/" + hash + ".css", nil
}

func asset(w http.ResponseWriter, kind, caching string, content []byte) {
	header := w.Header()
	header.Set("Content-Type", kind)
	header.Set("Cache-Control", caching)
	header.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	w.Write(content)
}

func serveSheet(w http.ResponseWriter, r *http.Request, name string) {
	hash := strings.TrimSuffix(name, ".css")
	if cache, err := sheets.In(r.Context()); err == nil {
		cache.lock.Lock()
		index := slices.IndexFunc(cache.kept, func(known sheet) bool { return known.hash == hash })
		var css string
		if index >= 0 {
			css = cache.kept[index].css
		}
		cache.lock.Unlock()
		if index >= 0 {
			asset(w, sheetType, immutable, []byte(css))
			return
		}
	}
	look, err := resolvedAppearance(r.Context(), nil)
	if err != nil {
		slog.WarnContext(r.Context(), "the site stylesheet could not be built", "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	compiled, _ := look["styles"].(object)
	asset(w, sheetType, shortLived, []byte(styles.Compile(compiled)))
}
