package procedures

import (
	"context"
	"strings"

	"aphel/change"
	"aphel/contracts/aiknowledge"
	"aphel/contracts/publication"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	longestTitle = 200
	longestIntro = 600
)

type Draft struct {
	Title   string
	Summary string
	Body    string
	TeamID  *string
}

func Enabled(ctx context.Context) (bool, error) {
	_, enabled, err := module.EnabledEntity(ctx, aiknowledge.Article)
	if err != nil || !enabled {
		return false, err
	}
	_, found, err := module.Provider[publication.Publisher](ctx)
	return found, err
}

func optional(written string) any {
	if written == "" {
		return nil
	}
	return written
}

func Publish(ctx context.Context, tx *database.Tx, draft *Draft, reason string) (change.Ref, error) {
	publisher, found, err := module.Provider[publication.Publisher](ctx)
	if err != nil {
		return change.Ref{}, err
	}
	if !found {
		return change.Ref{}, fault.New(fault.Internal, "", "the knowledge base needs the publication module")
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return change.Ref{}, err
	}
	entity, err := registry.Require(aiknowledge.Article)
	if err != nil {
		return change.Ref{}, err
	}
	written, err := records.CreateIn(ctx, tx, entity, &records.Input{Values: record.Values{
		"draft_title":   text.Truncate(strings.TrimSpace(draft.Title), longestTitle),
		"draft_summary": optional(text.Truncate(strings.TrimSpace(draft.Summary), longestIntro)),
		"draft_body":    strings.TrimSpace(draft.Body),
		"team_id":       draft.TeamID,
	}})
	if err != nil {
		return change.Ref{}, err
	}
	return written.Record, publisher.Publish(ctx, tx, written.Record, reason)
}
