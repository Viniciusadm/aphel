package knowledge

import (
	"context"
	"strconv"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/ai"
	"aphel/contracts/publication"
	"aphel/module"
	"aphel/query"
	"aphel/record"
)

const (
	collection = "knowledge"
	embedTask  = "knowledge.embeddings"
	vectorPage = 200
)

func canCompare(ctx context.Context) (bool, error) {
	gateway, found, err := module.Provider[ai.Gateway](ctx)
	if err != nil || !found {
		return false, err
	}
	return gateway.Routed(ctx, embedTask)
}

func groupOf(id string, text content) ai.VectorGroup {
	group := ai.VectorGroup{Group: id}
	for index, chunk := range text.chunks() {
		group.Items = append(group.Items, ai.VectorItem{ID: strconv.Itoa(index), Text: chunk})
	}
	return group
}

func listens(event string) bool {
	return event == publication.EventActivated || event == publication.EventWithdrawn || strings.HasPrefix(event, article+".")
}

func index(ctx context.Context, event change.Event) error {
	if event.Record == nil || event.Record.Type != article {
		return nil
	}
	ctx = access.With(ctx, access.System())
	if ready, err := canCompare(ctx); err != nil || !ready {
		return err
	}
	vectors, err := ai.FindVectors(ctx)
	if err != nil {
		return err
	}
	texts, err := readable(ctx, []string{event.Record.ID})
	if err != nil {
		return err
	}
	if text, ok := texts[event.Record.ID]; ok {
		return vectors.Replace(ctx, embedTask, collection, groupOf(event.Record.ID, text))
	}
	return vectors.Remove(ctx, collection, event.Record.ID)
}

func groups(ctx context.Context) ([]ai.VectorGroup, error) {
	var found []ai.VectorGroup
	err := each(ctx, query.Where(stateField, query.Eq, publication.Published), vectorPage, func(page []record.Values) bool {
		for _, values := range page {
			if text, ok := published(values); ok {
				found = append(found, groupOf(written(values, "id"), text))
			}
		}
		return true
	})
	return found, err
}
