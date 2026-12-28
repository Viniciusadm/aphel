package notes

import (
	"aphel/files"
	"aphel/module"
	"aphel/payload"
)

type Visibility string

const (
	Team    Visibility = "team"
	Private Visibility = "private"
)

func (Visibility) Choices() []string { return []string{"team", "private"} }

type New struct {
	_          payload.Strict
	RecordType string      `json:"record_type"`
	RecordID   string      `json:"record_id"`
	Body       string      `json:"body"`
	Visibility *Visibility `json:"visibility"`
	Pinned     *bool       `json:"pinned"`
	ParentID   *string     `json:"parent_id"`
}

type Changes struct {
	_          payload.Strict
	Body       *string     `json:"body"`
	Visibility *Visibility `json:"visibility"`
	Pinned     *bool       `json:"pinned"`
}

type Change struct {
	ID         string      `json:"id"`
	Body       *string     `json:"body"`
	Visibility *Visibility `json:"visibility"`
	Pinned     *bool       `json:"pinned"`
}

type Listed struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
	module.Window
}

type Chosen struct {
	ID string `json:"id"`
}

type Pinned struct {
	ID     string `json:"id"`
	Pinned bool   `json:"pinned"`
}

type View struct {
	ID         string      `json:"id"`
	RecordType string      `json:"record_type"`
	RecordID   string      `json:"record_id"`
	ParentID   *string     `json:"parent_id"`
	Replies    int         `json:"reply_count"`
	AuthorID   *string     `json:"author_id"`
	Author     *files.User `json:"author"`
	Body       string      `json:"body"`
	Visibility Visibility  `json:"visibility"`
	Pinned     bool        `json:"pinned"`
	CreatedAt  string      `json:"created_at"`
	UpdatedAt  string      `json:"updated_at"`
}

type Page struct {
	Data  []View `json:"data"`
	Total int    `json:"total"`
}

type Deleted struct {
	Deleted bool `json:"deleted"`
}

var (
	List   = module.Operation[Listed, *Page]{Key: "notes.list"}
	Get    = module.Operation[Chosen, *View]{Key: "notes.get"}
	Create = module.Operation[New, *View]{Key: "notes.create"}
	Update = module.Operation[Change, *View]{Key: "notes.update"}
	Pin    = module.Operation[Pinned, *View]{Key: "notes.pin"}
	Delete = module.Operation[Chosen, *Deleted]{Key: "notes.delete"}
)
