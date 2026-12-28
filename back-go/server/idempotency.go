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

	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/organization"
	"aphel/tenant"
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

func (k keyedRequest) begin(ctx context.Context) (*storedAnswer, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	for range beginAttempts {
		started, err := k.start(ctx, db)
		if err != nil || started {
			return nil, err
		}
		found, err := database.First(ctx, db, func(row database.Row) (found storedAnswer, err error) {
			return found, row.Scan(&found.hash, &found.status, &found.contentType, &found.body)
		}, "SELECT request_hash, response_status, response_content_type, response_body FROM idempotency_keys WHERE scope_hash = ? AND idempotency_key = ?", k.scope, k.key)
		if err != nil {
			return nil, err
		}
		if found == nil {
			continue
		}
		if found.hash != k.hash {
			return nil, fault.New(fault.Validation, CodeKeyReused, "this Idempotency-Key was already used with a different request")
		}
		if found.status != nil {
			return found, nil
		}
		break
	}
	return nil, fault.New(fault.Conflict, CodeKeyInProcess, "a request with this Idempotency-Key is still being processed; retry later")
}

func (k keyedRequest) start(ctx context.Context, db *database.DB) (bool, error) {
	now := clock.Now()
	expires := now.Add(keyRetention)
	_, err := database.Exec(ctx, db, "INSERT INTO idempotency_keys (scope_hash, idempotency_key, request_hash, started_at, expires_at) VALUES (?, ?, ?, ?, ?)",
		k.scope, k.key, k.hash, now, expires)
	if !database.Duplicated(err) {
		return err == nil, err
	}
	reclaimed, err := database.Exec(ctx, db, "UPDATE idempotency_keys SET request_hash = ?, response_status = NULL, response_content_type = NULL, response_body = NULL, "+
		"started_at = ?, completed_at = NULL, expires_at = ? WHERE scope_hash = ? AND idempotency_key = ? "+
		"AND (expires_at <= ? OR (response_status IS NULL AND started_at <= ? AND request_hash = ?))",
		k.hash, now, expires, k.scope, k.key, now, now.Add(-inProgressLimit), k.hash)
	return reclaimed == 1, err
}

func (k keyedRequest) complete(ctx context.Context, answer *capture) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	var kind *string
	if written := answer.Header().Get("Content-Type"); written != "" {
		kind = &written
	}
	_, err = database.Exec(ctx, db, "UPDATE idempotency_keys SET response_status = ?, response_content_type = ?, response_body = ?, completed_at = ? "+
		"WHERE scope_hash = ? AND idempotency_key = ? AND request_hash = ? AND response_status IS NULL",
		answer.status, kind, answer.body.Bytes(), clock.Now(), k.scope, k.key, k.hash)
	return err
}

func (k keyedRequest) release(ctx context.Context) {
	db, err := tenant.DB(ctx)
	if err == nil {
		_, err = database.Exec(ctx, db, "DELETE FROM idempotency_keys WHERE scope_hash = ? AND idempotency_key = ? AND request_hash = ? AND response_status IS NULL", k.scope, k.key, k.hash)
	}
	if err != nil {
		slog.WarnContext(ctx, "could not release the idempotency key", "error", err)
	}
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
