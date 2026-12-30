package timeline

import (
	"aphel/field"
	"aphel/files"
	"aphel/module"
)

type Query struct {
	RecordType string  `json:"record_type" query:"record_type"`
	RecordID   string  `json:"record_id" query:"record_id"`
	Cursor     *string `json:"cursor" query:"cursor"`
	Kinds      *string `json:"kinds" query:"kinds"`
	PerPage    *uint32 `json:"per_page" query:"per_page"`
}

type Item struct {
	ID         string        `json:"id"`
	Kind       string        `json:"kind"`
	OccurredAt string        `json:"occurred_at"`
	Actor      *files.User   `json:"actor"`
	Title      string        `json:"title"`
	Body       *string       `json:"body"`
	Record     *LinkedRecord `json:"record"`
	Metadata   any           `json:"metadata"`
}

type Meta struct {
	NextCursor *string `json:"next_cursor"`
}

type Page struct {
	Data []Item `json:"data"`
	Meta Meta   `json:"meta"`
}

type KindView struct {
	Key    string       `json:"key"`
	Labels field.Labels `json:"labels"`
}

var (
	Read  = module.Operation[Query, *Page]{Key: "timeline.page"}
	Kinds = module.Operation[Query, []KindView]{Key: "timeline.kinds"}
)
