package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aphel/fault"
	"aphel/payload"
)

const LargestBody = 2 << 20

type Data[T any] struct {
	Data T `json:"data"`
}

func JSON(w http.ResponseWriter, status int, value any) error {
	content, err := payload.Encode(value)
	if err != nil {
		return fault.Wrap(err, "could not write the answer")
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	w.WriteHeader(status)
	_, err = w.Write(content)
	if err != nil {
		slog.Debug("the client left before the answer", "error", err)
	}
	return nil
}

func Answer[T any](w http.ResponseWriter, status int, value T) error {
	return JSON(w, status, Data[T]{value})
}

func Empty(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func Fail(w http.ResponseWriter, r *http.Request, err error) {
	var plain *plainError
	if errors.As(err, &plain) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(plain.status)
		io.WriteString(w, plain.message)
		return
	}
	known := fault.From(err)
	status := known.Status()
	if status >= http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "request failed", "error", known, "method", r.Method, "path", r.URL.Path)
	}
	if details, ok := known.Details.(map[string]any); ok && status == http.StatusTooManyRequests {
		if seconds, ok := details["retry_after"].(int64); ok {
			w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		}
	}
	if err := JSON(w, status, known); err != nil {
		slog.ErrorContext(r.Context(), "could not write an error", "error", err)
	}
}

func Body[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var value T
	if !hasJSON(r) {
		return value, fault.New(fault.Validation, "", "Expected request with `Content-Type: application/json`")
	}
	content, err := ReadAll(w, r, LargestBody)
	if err != nil {
		return value, err
	}
	return value, payload.Decode(content, &value)
}

func ReadAll(w http.ResponseWriter, r *http.Request, largest int64) ([]byte, error) {
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, largest))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return nil, fault.New(fault.TooLarge, "payload_too_large", "the request body is larger than this route accepts")
	}
	if err != nil {
		return nil, fault.New(fault.Validation, "", "could not read the body: "+err.Error())
	}
	return content, nil
}

func hasJSON(r *http.Request) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		kind, _, _ = strings.Cut(strings.ToLower(r.Header.Get("Content-Type")), ";")
		kind = strings.TrimSpace(kind)
	}
	subtype, ok := strings.CutPrefix(kind, "application/")
	return ok && (subtype == "json" || strings.HasSuffix(subtype, "+json"))
}

func ExpectedVersion(r *http.Request) (*time.Time, error) {
	if len(r.Header.Values("If-Match")) == 0 {
		return nil, nil
	}
	written := strings.TrimSpace(r.Header.Get("If-Match"))
	for strings.HasPrefix(written, "W/") {
		written = written[2:]
	}
	moment, err := time.Parse(time.RFC3339, strings.Trim(written, `"`))
	if err != nil {
		return nil, fault.Field("invalid If-Match header", "If-Match", "must be the updated_at of the resource in ISO-8601")
	}
	return &moment, nil
}

func Respond(w http.ResponseWriter, status int) func(value any, err error) error {
	return func(value any, err error) error {
		if err != nil {
			return err
		}
		return Answer(w, status, value)
	}
}

func Done(w http.ResponseWriter, err error) error {
	if err != nil {
		return err
	}
	return Empty(w)
}
