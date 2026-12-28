package remote_calendar

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"aphel/fault"
	"aphel/oauth"
)

type Request struct {
	Method string
	URL    string
	Token  string
	Prefer string
	Body   any
	Cursor bool
}

func (r *Request) build(ctx context.Context) (*http.Request, error) {
	var content bytes.Buffer
	if r.Body != nil {
		if err := json.NewEncoder(&content).Encode(r.Body); err != nil {
			return nil, err
		}
	}
	request, err := http.NewRequestWithContext(ctx, r.Method, r.URL, &content)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+r.Token)
	if r.Body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if r.Prefer != "" {
		request.Header.Set("Prefer", r.Prefer)
	}
	return request, nil
}

func refused(status int, cursor bool) error {
	slog.Warn("calendar provider request refused", "status", status)
	switch {
	case status == http.StatusGone && cursor:
		return fault.New(fault.Validation, CodeCursorExpired, "the sync cursor expired")
	case status == http.StatusNotFound || status == http.StatusGone:
		return fault.New(fault.NotFound, CodeEventNotFound, "the calendar event no longer exists")
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fault.New(fault.Forbidden, CodeFailed, "the calendar provider refused the access; check the granted permissions")
	case status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
		return fault.New(fault.Configuration, "", "the calendar provider is unavailable, try again later")
	}
	return fault.New(fault.Validation, CodeFailed, "the calendar provider refused the request")
}

func Send[T any](ctx context.Context, wanted *Request) (answer T, err error) {
	request, err := wanted.build(ctx)
	if err != nil {
		return answer, err
	}
	status, content, err := oauth.Do(request)
	switch {
	case err != nil:
		return answer, fault.New(fault.Configuration, "", "the calendar provider could not be reached")
	case status < http.StatusOK || status >= http.StatusMultipleChoices:
		return answer, refused(status, wanted.Cursor)
	case status == http.StatusNoContent || len(content) == 0:
		return answer, nil
	}
	if json.Unmarshal(content, &answer) != nil {
		return answer, fault.New(fault.Validation, CodeFailed, "the calendar provider answered with invalid JSON")
	}
	return answer, nil
}
