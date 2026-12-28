package followers

import (
	"context"

	"aphel/change"
	"aphel/field"
)

type BodyField struct {
	Record change.Ref
	Field  string
}

type Followed struct {
	Targets   []change.Ref
	Required  []change.Ref
	Headline  field.Labels
	Body      *string
	BodyField *BodyField
	Changes   bool
}

type Source struct {
	Key     string
	Accepts func(event string) bool
	Signal  func(event *change.Event) *Followed
	Visible func(ctx context.Context, recipient string, event *change.Event) (bool, error)
}
