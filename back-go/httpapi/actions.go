package httpapi

import (
	"context"
	"net/http"
	"time"
)

func Listing[T any](find func(context.Context) (T, error)) Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return Respond(w, http.StatusOK)(find(r.Context()))
	}
}

func Finding[T any](name string, find func(context.Context, string) (T, error)) Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return Respond(w, http.StatusOK)(find(r.Context(), r.PathValue(name)))
	}
}

func Removing(name string, remove func(context.Context, string) error) Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return Done(w, remove(r.Context(), r.PathValue(name)))
	}
}

func Taking[B, T any](status int, act func(context.Context, B) (T, error)) Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		request, err := Body[B](w, r)
		if err != nil {
			return err
		}
		return Respond(w, status)(act(r.Context(), request))
	}
}

func Changing[B, T any](status int, name string, act func(context.Context, string, B) (T, error)) Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		request, err := Body[B](w, r)
		if err != nil {
			return err
		}
		return Respond(w, status)(act(r.Context(), r.PathValue(name), request))
	}
}

func Revising[B, T any](name string, act func(context.Context, string, *time.Time, *B) (T, error)) Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		expected, err := ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := Body[B](w, r)
		if err != nil {
			return err
		}
		return Respond(w, http.StatusOK)(act(r.Context(), r.PathValue(name), expected, &request))
	}
}
