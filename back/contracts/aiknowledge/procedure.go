package aiknowledge

import (
	"context"
	"strings"

	"aphel/contracts/publication"
	"aphel/database"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	longestTitle   = 200
	longestSummary = 600
)

type Draft struct {
	Title   string
	Summary string
	Body    string
	TeamID  *string
}

type Procedures struct {
	publisher publication.Publisher
	entity    *record.Entity
}

func FindProcedures(ctx context.Context) (*Procedures, error) {
	entity, enabled, err := module.EnabledEntity(ctx, Article)
	if err != nil || !enabled || entity == nil {
		return nil, err
	}
	publisher, found, err := module.Provider[publication.Publisher](ctx)
	if err != nil || !found {
		return nil, err
	}
	return &Procedures{publisher, entity}, nil
}

func (d *Draft) values() record.Values {
	values := record.Values{
		"draft_title": text.Truncate(strings.TrimSpace(d.Title), longestTitle), "draft_summary": nil, "draft_body": strings.TrimSpace(d.Body), "team_id": nil,
	}
	if summary := text.Truncate(strings.TrimSpace(d.Summary), longestSummary); summary != "" {
		values["draft_summary"] = summary
	}
	if d.TeamID != nil {
		values["team_id"] = *d.TeamID
	}
	return values
}

func (p *Procedures) Publish(ctx context.Context, tx *database.Tx, draft *Draft, reason string) (string, error) {
	written, err := records.InputFrom(draft.values())
	if err != nil {
		return "", err
	}
	article, err := records.CreateIn(ctx, tx, p.entity, written)
	if err != nil {
		return "", err
	}
	return article.Record.ID, p.publisher.Publish(ctx, tx, article.Record, reason)
}
