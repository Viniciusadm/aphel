package reminders

import (
	"aphel/contracts/timeline"
	"aphel/module"
	"aphel/payload"
)

type Status string

const (
	Pending   Status = "pending"
	Sent      Status = "sent"
	Dismissed Status = "dismissed"
)

func (Status) Choices() []string { return []string{"pending", "sent", "dismissed"} }

type Listed struct {
	Status     *string `json:"status" query:"status"`
	RecordType *string `json:"record_type" query:"record_type"`
	RecordID   *string `json:"record_id" query:"record_id"`
}

type ListInput struct {
	Listed
	module.Window
}

type New struct {
	_          payload.Strict
	RemindAt   string  `json:"remind_at"`
	Note       *string `json:"note"`
	RecordType *string `json:"record_type"`
	RecordID   *string `json:"record_id"`
}

type Chosen struct {
	ID string `json:"id"`
}

type Reminder struct {
	ID         string                 `json:"id"`
	RemindAt   string                 `json:"remind_at"`
	Note       *string                `json:"note"`
	Status     Status                 `json:"status"`
	SentAt     *string                `json:"sent_at"`
	RecordType *string                `json:"record_type"`
	RecordID   *string                `json:"record_id"`
	Record     *timeline.LinkedRecord `json:"record"`
	CreatedAt  string                 `json:"created_at"`
	UpdatedAt  string                 `json:"updated_at"`
}

type Page struct {
	Data  []Reminder `json:"data"`
	Total int        `json:"total"`
}

type Deleted struct {
	Deleted bool `json:"deleted"`
}

var (
	List   = module.Operation[ListInput, *Page]{Key: KeyList}
	Create = module.Operation[New, *Reminder]{Key: KeyCreate}
	Delete = module.Operation[Chosen, *Deleted]{Key: KeyDelete}
)
