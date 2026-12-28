package ai

import (
	"context"

	"aphel/query"
	"aphel/records"
)

type Listing struct {
	Section string
	Kind    string
	Keys    []string
	Limit   int
}

func (l *Listing) Sections(ctx context.Context, request *ContextRequest, column string) ([]Section, error) {
	items, _, err := records.Rows(ctx, l.Kind, &query.Query{Filter: query.Where(column, "eq", request.ID), Archived: query.WithoutArchived, Limit: l.Limit})
	if err != nil {
		return nil, err
	}
	section, listed := Section{Key: l.Section, Sources: []Source{}}, make([]any, 0, len(items))
	for _, item := range items {
		projected := map[string]any{}
		for _, key := range l.Keys {
			if value, visible := item[key]; visible {
				projected[key] = value
			}
		}
		if source, identified := SourceOf(l.Kind, item); identified {
			section.Sources = append(section.Sources, source)
		}
		clean, err := request.Clean(ctx, l.Kind, projected)
		if err != nil {
			return nil, err
		}
		listed = append(listed, clean)
	}
	section.Data = listed
	return []Section{section}, nil
}
