package party

import (
	"context"

	"aphel/change"
	"aphel/database"
	"aphel/module"
	"aphel/record"
)

func PublicEvents(event string, resource change.PublicResource, one string) []change.PublicEvent {
	article := "A " + one
	return []change.PublicEvent{
		{Type: event + ".created", Resource: resource, Description: article + " was created"},
		{Type: event + ".updated", Resource: resource, Description: "Fields of a " + one + " changed", Previous: &change.Previous{Changes: true}},
		{Type: event + ".deleted", Resource: resource, Description: article + " was moved to the trash", Deleted: true},
		{Type: event + ".archived", Resource: resource, Description: article + " was archived"},
		{Type: event + ".unarchived", Resource: resource, Description: article + " was unarchived"},
		{Type: event + ".merged", Resource: resource, Description: "Another " + one + " was merged into this one"},
	}
}

func Identified(kind string) *record.Hooks {
	return &record.Hooks{Priority: module.UsualPriority, Types: []string{kind}, Validating: func(ctx context.Context, _ *database.Tx, write *record.Write) error {
		return CheckIdentifiers(ctx, write)
	}}
}
