package notifications

import (
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/notifications"
	"aphel/fault"
	"aphel/files"
)

const (
	codeNotFound = "notification_not_found"

	longestCursor = 256
	usualPage     = 25
	largestPage   = 100
)

type inboxQuery struct {
	Unread  *bool   `query:"unread"`
	Cursor  *string `query:"cursor"`
	PerPage *uint32 `query:"per_page"`
}

type cursor struct {
	moment time.Time
	id     string
}

type inboxPage struct {
	Data []Notification `json:"data"`
	Meta inboxMeta      `json:"meta"`
}

type inboxMeta struct {
	Next *string `json:"next_cursor"`
}

type Notification struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	Title      string         `json:"title"`
	Body       *string        `json:"body"`
	RecordType *string        `json:"record_type"`
	RecordID   *string        `json:"record_id"`
	Actor      *files.User    `json:"actor"`
	Link       *string        `json:"link"`
	Data       map[string]any `json:"data"`
	Read       bool           `json:"read"`
	ReadAt     *string        `json:"read_at"`
	CreatedAt  string         `json:"created_at"`
}

func shown(view *notifications.View) Notification {
	answer := Notification{
		ID: view.ID, Kind: view.Kind, Title: view.Title, Body: view.Body, Actor: view.Actor, Link: view.Link, Data: view.Data,
		Read: view.ReadAt != nil, ReadAt: clock.OptionalText(view.ReadAt), CreatedAt: clock.Text(view.CreatedAt),
	}
	if view.Record != nil {
		answer.RecordType, answer.RecordID = &view.Record.Type, &view.Record.ID
	}
	return answer
}

func (c cursor) encode() string {
	return hex.EncodeToString([]byte(strconv.FormatInt(c.moment.UnixMicro(), 10) + "|" + c.id))
}

func decodeCursor(written string) (*cursor, bool) {
	content, err := hex.DecodeString(written)
	if err != nil || len(written) > longestCursor {
		return nil, false
	}
	moment, id, found := strings.Cut(string(content), "|")
	micros, err := strconv.ParseInt(moment, 10, 64)
	id, valid := clock.ParseID(id)
	if err != nil || !found || !valid {
		return nil, false
	}
	return &cursor{time.UnixMicro(micros).UTC(), id}, true
}

func listInbox(ctx context.Context, wanted inboxQuery) (*inboxPage, error) {
	size := usualPage
	if wanted.PerPage != nil {
		if size = int(*wanted.PerPage); size < 1 || size > largestPage {
			return nil, fault.Field("invalid pagination parameters", "per_page", fmt.Sprintf("must be an integer between 1 and %d", largestPage))
		}
	}
	var after *cursor
	if wanted.Cursor != nil && *wanted.Cursor != "" {
		var valid bool
		if after, valid = decodeCursor(*wanted.Cursor); !valid {
			return nil, fault.Field("invalid cursor", "cursor", "must be the meta.next_cursor of a previous page")
		}
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found, err := findInbox(ctx, scope.UserID, wanted.Unread != nil && *wanted.Unread, after, size+1)
	if err != nil {
		return nil, err
	}
	page := &inboxPage{Data: []Notification{}}
	if len(found) > size {
		found = found[:size]
		next := cursor{found[size-1].CreatedAt, found[size-1].ID}.encode()
		page.Meta.Next = &next
	}
	for index := range found {
		page.Data = append(page.Data, shown(&found[index].View))
	}
	return page, nil
}

type count struct {
	Count int64 `json:"count"`
}

func unreadCount(ctx context.Context) (*count, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found, err := countUnread(ctx, scope.UserID)
	return &count{found}, err
}

type updated struct {
	Updated int64 `json:"updated"`
}

func readAll(ctx context.Context) (*updated, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	changed, err := markAllRead(ctx, scope.UserID)
	return &updated{changed}, err
}

func read(ctx context.Context, written string) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	missing := fault.New(fault.NotFound, codeNotFound, "notification was not found")
	id, valid := clock.ParseID(written)
	if !valid {
		return missing
	}
	found, err := markRead(ctx, scope.UserID, id)
	if err == nil && !found {
		return missing
	}
	return err
}
