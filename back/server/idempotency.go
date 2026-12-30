package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"aphel/fault"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/organization"
)

const (
	keyHeader      = "Idempotency-Key"
	replayedHeader = "Idempotent-Replayed"

	longestKey       = 255
	largestStored    = 1 << 20
	multipartExtra   = 1 << 20
	smallestBuffer   = 2 << 20
	beginAttempts    = 3
	keyRetention     = 24 * time.Hour
	inProgressLimit  = 10 * time.Minute
	CodeKeyReused    = "idempotency_key_reused"
	CodeKeyInProcess = "idempotency_key_in_progress"
)

type keyedRequest struct {
	scope, key, hash string
}

type storedAnswer struct {
	hash        string
	status      *int
	contentType *string
	body        []byte
}

type idempotent struct {
	gate *identity.Gate
	next http.Handler
}

func (i idempotent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Values(keyHeader)) == 0 || r.Method != http.MethodPost || !acceptsKey(r.URL.Path) {
		i.next.ServeHTTP(w, r)
		return
	}
	scope, known := i.gate.IdempotencyScope(r)
	if !known {
		i.next.ServeHTTP(w, r)
		return
	}
	if err := i.once(w, r, scope); err != nil {
		httpapi.Fail(w, r, err)
	}
}

func acceptsKey(path string) bool {
	for _, excluded := range []string{"/api/v1/auth/", "/api/v1/installer", hooksPrefix} {
		if strings.HasPrefix(path, excluded) {
			return false
		}
	}
	return strings.HasPrefix(path, "/api/v1/")
}

func (i idempotent) once(w http.ResponseWriter, r *http.Request, scope string) error {
	key := strings.TrimSpace(r.Header.Get(keyHeader))
	if key == "" || len(key) > longestKey || strings.ContainsFunc(key, func(letter rune) bool { return letter < 0x20 || letter > 0x7e }) {
		return fault.Field("invalid Idempotency-Key header", keyHeader, "must have between 1 and 255 printable ASCII characters")
	}
	config, err := organization.Configuration(r.Context())
	if err != nil {
		return err
	}
	largest := max(config.MaxUpload()+multipartExtra, smallestBuffer)
	body, err := io.ReadAll(io.LimitReader(r.Body, largest+1))
	if err != nil {
		return fault.New(fault.Validation, "", "could not read the body: "+err.Error())
	}
	original := r.Body
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(body), original), original}
	if int64(len(body)) > largest {
		i.next.ServeHTTP(w, r)
		return nil
	}
	request := keyedRequest{scope, key, fingerprint(r.Method, r.URL.RequestURI(), body)}
	previous, err := request.begin(r.Context())
	if err != nil {
		return err
	}
	if previous != nil {
		return previous.replay(w)
	}
	return i.keep(w, r, request)
}

func (i idempotent) keep(w http.ResponseWriter, r *http.Request, request keyedRequest) error {
	answer := &capture{ResponseWriter: w}
	finished := false
	ctx := context.WithoutCancel(r.Context())
	defer func() {
		if !finished {
			request.release(ctx)
		}
	}()
	i.next.ServeHTTP(answer, r)
	if answer.status >= http.StatusInternalServerError || answer.status == http.StatusTooManyRequests || answer.overflow {
		return nil
	}
	if err := request.complete(ctx, answer); err != nil {
		slog.WarnContext(ctx, "could not store the idempotent response", "error", err)
		return nil
	}
	finished = true
	return nil
}

type capture struct {
	http.ResponseWriter
	status   int
	body     bytes.Buffer
	overflow bool
}

func (c *capture) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
	c.ResponseWriter.WriteHeader(status)
}

func (c *capture) Write(content []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	if c.overflow = c.overflow || c.body.Len()+len(content) > largestStored; !c.overflow {
		c.body.Write(content)
	}
	return c.ResponseWriter.Write(content)
}

func (c *capture) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func fingerprint(method, path string, body []byte) string {
	sum := sha256.New()
	io.WriteString(sum, strings.ToUpper(method)+"\n"+path+"\n")
	sum.Write(body)
	return hex.EncodeToString(sum.Sum(nil))
}

func (s *storedAnswer) replay(w http.ResponseWriter) error {
	if s.contentType != nil {
		w.Header().Set("Content-Type", *s.contentType)
	}
	w.Header().Set(replayedHeader, "true")
	w.WriteHeader(*s.status)
	_, err := w.Write(s.body)
	if err != nil {
		slog.Debug("the client left before the replay", "error", err)
	}
	return nil
}
