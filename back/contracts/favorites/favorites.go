package favorites

import (
	"context"

	"aphel/module"
	"aphel/payload"
)

type View struct {
	RecordType string
	Name       string
}

type ViewSource func(ctx context.Context, ids []string) (map[string]View, error)

type New struct {
	_          payload.Strict
	Type       Kind    `json:"favorite_type"`
	RecordType *string `json:"record_type"`
	RecordID   *string `json:"record_id"`
	ViewID     *string `json:"view_id"`
}

type Kind string

const (
	Record Kind = "record"
	Saved  Kind = "view"
)

func (Kind) Choices() []string { return []string{"record", "view"} }

type Favorite struct {
	ID         string  `json:"id"`
	Type       Kind    `json:"favorite_type"`
	RecordType string  `json:"record_type"`
	RecordID   *string `json:"record_id"`
	ViewID     *string `json:"view_id"`
	Title      *string `json:"title"`
	Available  bool    `json:"available"`
	Position   int     `json:"position"`
	CreatedAt  string  `json:"created_at"`
}

type Favorites struct {
	Data []Favorite `json:"data"`
}

type Chosen struct {
	ID string `json:"id"`
}

type Deleted struct {
	Deleted bool `json:"deleted"`
}

var (
	List   = module.Operation[struct{}, *Favorites]{Key: "favorites.list"}
	Add    = module.Operation[New, *Favorite]{Key: "favorites.add"}
	Remove = module.Operation[Chosen, *Deleted]{Key: "favorites.remove"}
)
