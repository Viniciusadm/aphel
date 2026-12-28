package email

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	contract "aphel/contracts/email"
	"aphel/contracts/followers"
	"aphel/contracts/timeline"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/payload"
)

const moduleKey = "email"

type mentioned struct {
	ThreadID   string     `json:"thread_id"`
	EmailID    string     `json:"email_id"`
	Visibility Visibility `json:"visibility"`
	Direction  *string    `json:"direction"`
}

var followedMail = &followers.Source{
	Key:     moduleKey,
	Accepts: func(event string) bool { return event == contract.EventReceived || event == eventSent },
	Signal: func(event *change.Event) *followers.Followed {
		var about mentioned
		if payload.Decode(event.Payload, &about) == nil && about.Visibility == private {
			return nil
		}
		followed := &followers.Followed{Headline: field.Localized("A record you follow has a new email", "Um registro que você segue tem um novo e-mail")}
		if event.Record != nil {
			followed.Targets = []change.Ref{*event.Record}
		}
		return followed
	},
	Visible: func(ctx context.Context, recipient string, event *change.Event) (bool, error) {
		app, err := module.From(ctx)
		if err != nil {
			return false, err
		}
		scope, err := app.LoadScope(ctx, recipient)
		if err != nil || scope == nil || !scope.Has(canRead) {
			return false, err
		}
		var about mentioned
		if payload.Decode(event.Payload, &about) != nil || about.ThreadID == "" {
			return false, nil
		}
		return threadVisibleTo(ctx, about.ThreadID, recipient)
	},
}

func isMailEvent(event string) bool {
	return strings.HasPrefix(event, "email.") || strings.HasPrefix(event, "email_thread.")
}

var timelineMail = &timeline.EventExtension{Restrict: restrictTimeline, Enrich: enrichTimeline}

func restrictTimeline(ctx context.Context, s *database.Statement, request *timeline.Request) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	state, err := app.State(ctx)
	if err != nil {
		return err
	}
	onlyVisibleMail(s, scope.UserID, request.Subject, state.Enabled(moduleKey) && scope.Has(canRead))
	return nil
}

type shownMail struct {
	ThreadID  string       `json:"thread_id"`
	Subject   string       `json:"subject"`
	Direction *string      `json:"direction"`
	Access    Access       `json:"access"`
	Snippet   *string      `json:"snippet"`
	From      *Participant `json:"from"`
}

func mentionedIn(entries []timeline.Entry) (about map[int]mentioned, threadIDs, emailIDs []string) {
	about = map[int]mentioned{}
	for index := range entries {
		metadata, known := entries[index].Metadata.(*timeline.EventMetadata)
		var found mentioned
		if !known || !isMailEvent(metadata.Type) || json.Unmarshal(metadata.Payload, &found) != nil || found.ThreadID == "" {
			continue
		}
		about[index], threadIDs = found, append(threadIDs, found.ThreadID)
		if found.EmailID != "" {
			emailIDs = append(emailIDs, found.EmailID)
		}
	}
	return about, threadIDs, emailIDs
}

func enrichTimeline(ctx context.Context, entries []timeline.Entry) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	about, threadIDs, emailIDs := mentionedIn(entries)
	if len(about) == 0 {
		return nil
	}
	threads, err := threadsWithIDs(ctx, threadIDs)
	if err != nil {
		return err
	}
	excerpts, err := excerptsOf(ctx, emailIDs)
	if err != nil {
		return err
	}
	for index, found := range about {
		thread := threads[found.ThreadID]
		if thread == nil {
			continue
		}
		if thread.Access = thread.Visibility.accessOf(thread.ownedBy(scope.UserID)); thread.Access != hidden {
			entries[index].Metadata.(*timeline.EventMetadata).Email = thread.excerpt(excerpts[found.EmailID], found.Direction)
		}
	}
	return nil
}

func (t *Thread) excerpt(message *Message, direction *string) *shownMail {
	shown := &shownMail{ThreadID: t.ID, Subject: t.Subject, Direction: direction, Access: t.Access, Snippet: t.Snippet}
	if message != nil {
		written := string(message.Direction)
		shown.Direction, shown.Snippet = &written, message.Preview
		if message.Subject != "" {
			shown.Subject = message.Subject
		}
		if len(message.Participants) > 0 {
			shown.From = &message.Participants[0]
		}
	}
	if t.Access != complete {
		shown.Snippet = nil
	}
	return shown
}

func countEngagement(ctx context.Context, event change.Event) error {
	if event.Record == nil {
		return nil
	}
	projections, err := module.AllExtensions[*contract.EngagementProjection](ctx)
	if err != nil {
		return err
	}
	matching := slices.DeleteFunc(slices.Clone(projections), func(known *contract.EngagementProjection) bool { return known.RecordType != event.Record.Type })
	switch len(matching) {
	case 0:
		return nil
	case 1:
		return matching[0].Refresh(ctx, event.Record.ID, func(ctx context.Context, tx *database.Tx) (*contract.Engagement, error) {
			return readEngagement(ctx, tx, *event.Record)
		})
	}
	return fault.Newf(fault.Configuration, "", "multiple email engagement projections for %s", event.Record.Type)
}
