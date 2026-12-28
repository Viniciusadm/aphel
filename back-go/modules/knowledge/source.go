package knowledge

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/contracts/aiknowledge"
	"aphel/record"
	"aphel/text"
)

const (
	origin          = "article"
	longestItem     = 600
	longestQuestion = 480
	itemPage        = 100
)

func itemOf(id, title, body string) aiknowledge.Item {
	path := "/knowledge/" + id
	return aiknowledge.Item{Kind: aiknowledge.Procedure, Origin: origin, ID: id, Title: title, Text: text.Truncate(body, longestItem), Path: &path}
}

func allItems(ctx context.Context, limit int) ([]aiknowledge.Item, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := scope.Visible(canRead); err != nil {
		return nil, nil
	}
	var items []aiknowledge.Item
	err = each(ctx, nil, itemPage, func(page []record.Values) bool {
		for _, values := range page {
			found, ok := published(values)
			if !ok {
				continue
			}
			item := itemOf(written(values, "id"), found.title, found.lead())
			if at, err := time.Parse(time.RFC3339Nano, written(values, "updated_at")); err == nil {
				item.UpdatedAt = &at
			}
			items = append(items, item)
		}
		return len(items) < limit
	})
	return items[:min(len(items), limit)], err
}

func itemsFor(ctx context.Context, message string, limit int) ([]aiknowledge.Item, error) {
	question := text.Cut(strings.Join(strings.Fields(message), " "), longestQuestion)
	if utf8.RuneCountInString(question) < shortestQuery {
		return nil, nil
	}
	most := uint32(limit)
	found, err := find(ctx, aiknowledge.SearchInput{Query: question, Limit: &most})
	if err != nil {
		return nil, err
	}
	items := make([]aiknowledge.Item, len(found.Items))
	for index, item := range found.Items {
		items[index] = itemOf(item.ArticleID, item.Title, item.Excerpt)
	}
	return items, nil
}
