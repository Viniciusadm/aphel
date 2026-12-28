package remote_calendar

import (
	"context"
	"net/http"

	"aphel/fault"
	"aphel/oauth"
)

type Events[E any] struct {
	URL    string
	Query  string
	Prefer string
	Owner  string
	Write  func(event *LocalEvent) any
	Read   func(answer *E) RemoteEvent
}

func (e *Events[E]) save(ctx context.Context, method, address, token string, event *LocalEvent) (*RemoteEvent, error) {
	answer, err := Send[E](ctx, &Request{Method: method, URL: address + e.Query, Token: token, Prefer: e.Prefer, Body: e.Write(event)})
	if err != nil {
		return nil, err
	}
	written := e.Read(&answer)
	if written.ID == "" {
		return nil, fault.New(fault.Internal, "", e.Owner+" answered without an event")
	}
	return &written, nil
}

func (e *Events[E]) address(id string) string { return e.URL + "/" + oauth.Segment(id) }

func (e *Events[E]) Create(ctx context.Context, token string, event *LocalEvent) (*RemoteEvent, error) {
	return e.save(ctx, http.MethodPost, e.URL, token, event)
}

func (e *Events[E]) Update(ctx context.Context, token, id string, event *LocalEvent) (*RemoteEvent, error) {
	return e.save(ctx, http.MethodPatch, e.address(id), token, event)
}

func (e *Events[E]) Delete(ctx context.Context, token, id string) error {
	_, err := Send[any](ctx, &Request{Method: http.MethodDelete, URL: e.address(id) + e.Query, Token: token})
	return err
}
