package notes

import (
	"context"
	"slices"

	"aphel/change"
	"aphel/contracts/notes"
	"aphel/database"
	"aphel/mailtext"
)

const (
	eventCreated  = "note.created"
	eventUpdated  = "note.updated"
	eventDeleted  = "note.deleted"
	eventPinned   = "note.pinned"
	eventUnpinned = "note.unpinned"
	eventRestored = "note.restored"
)

type happened struct {
	RecordType string           `json:"record_type"`
	RecordID   string           `json:"record_id"`
	Visibility notes.Visibility `json:"visibility"`
	Pinned     bool             `json:"pinned"`
}

type mentioning struct {
	happened
	Mentioned []string `json:"mentioned_user_ids"`
}

func differences(before, after *content) ([]change.Field, error) {
	var old, updated any
	private := false
	if before != nil {
		old, private = before, before.Visibility == notes.Private
	}
	if after != nil {
		updated, private = after, private || after.Visibility == notes.Private
	}
	changes, err := change.Between(old, updated)
	for index := range changes {
		if private && changes[index].Field == "body" {
			changes[index] = change.Redacted("body")
		}
	}
	return changes, err
}

func announced(next, previous *content) []string {
	if next.Visibility == notes.Private {
		return nil
	}
	mentioned := mailtext.Mentions(next.Body)
	if previous == nil || previous.Visibility == notes.Private {
		return mentioned
	}
	already := mailtext.Mentions(previous.Body)
	return slices.DeleteFunc(mentioned, func(id string) bool { return slices.Contains(already, id) })
}

func announce(ctx context.Context, tx *database.Tx, subject *note, events, mentions []string, changes []change.Field) error {
	reference := &change.Ref{Type: noteType, ID: subject.id}
	facts := happened{subject.record.Type, subject.record.ID, subject.Visibility, subject.Pinned}
	for _, event := range events {
		mutation := change.Mutation{Record: reference, Type: event, Payload: facts}
		if event == eventCreated || event == eventUpdated {
			mutation.Payload = mentioning{facts, append([]string{}, mentions...)}
		}
		if err := change.Publish(ctx, tx, mutation); err != nil {
			return err
		}
	}
	return change.Audit(ctx, tx, change.Mutation{Record: reference, Type: events[0], Changes: changes})
}
