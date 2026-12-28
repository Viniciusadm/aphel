package feed

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"aphel/fault"
	"aphel/httpapi"
	"aphel/payload"
)

const (
	streamEvery = time.Second
	streamTime  = 5 * time.Minute
	streamBatch = 200
	silence     = 15 * time.Second
)

type parameters struct {
	RecordTypes *string `query:"record_types"`
	Events      *string `query:"events"`
	Since       *uint64 `query:"since"`
	Limit       *uint32 `query:"limit"`
}

func Mount(r *httpapi.Group) {
	r.Get("/changes", list)
	r.Get("/changes/stream", stream)
}

func read(r *http.Request) (parameters, filter, error) {
	wanted, err := httpapi.Query[parameters](r)
	if err != nil {
		return wanted, filter{}, fault.New(fault.Validation, "", err.Error())
	}
	chosen, err := newFilter(r.Context(), wanted.RecordTypes, wanted.Events)
	return wanted, chosen, err
}

func start(ctx context.Context, since *uint64) (uint64, error) {
	if since != nil {
		return *since, nil
	}
	return latest(ctx)
}

func list(w http.ResponseWriter, r *http.Request) error {
	wanted, chosen, err := read(r)
	if err != nil {
		return err
	}
	since, err := start(r.Context(), wanted.Since)
	if err != nil {
		return err
	}
	limit := largestPage
	if wanted.Limit != nil {
		limit = int(min(*wanted.Limit, largestPage))
	}
	page, err := after(r.Context(), chosen, since, limit)
	if err != nil {
		return err
	}
	return httpapi.JSON(w, http.StatusOK, page)
}

func stream(w http.ResponseWriter, r *http.Request) error {
	wanted, chosen, err := read(r)
	if err != nil {
		return err
	}
	if resumed, err := strconv.ParseUint(r.Header.Get("Last-Event-ID"), 10, 64); err == nil {
		wanted.Since = &resumed
	}
	cursor, err := start(r.Context(), wanted.Since)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	control := http.NewResponseController(w)
	started, spoke := time.Now(), time.Now()
	for time.Since(started) < streamTime {
		written, next := follow(r.Context(), w, chosen, cursor)
		cursor = next
		if !written && time.Since(spoke) >= silence {
			written = true
			fmt.Fprint(w, ":\n\n")
		}
		if written {
			spoke = time.Now()
		}
		if control.Flush() != nil {
			return nil
		}
		select {
		case <-r.Context().Done():
			return nil
		case <-time.After(streamEvery):
		}
	}
	return nil
}

func follow(ctx context.Context, w http.ResponseWriter, chosen filter, cursor uint64) (written bool, next uint64) {
	page, err := after(ctx, chosen, cursor, streamBatch)
	if err != nil {
		fmt.Fprintf(w, "event: error\ndata: %s\n\n", fault.From(err).Public())
		return true, cursor
	}
	if page.Reset {
		fmt.Fprint(w, "event: reset\ndata: {}\n\n")
	}
	for _, change := range page.Data {
		if described, err := payload.Encode(change); err == nil {
			fmt.Fprintf(w, "event: change\nid: %d\ndata: %s\n\n", change.Seq, described)
		}
	}
	return page.Reset || len(page.Data) > 0, page.Next
}
