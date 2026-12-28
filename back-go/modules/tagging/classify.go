package tagging

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/tagging"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
)

func classifications(ctx context.Context) ([]tagging.Classification, error) {
	native, err := module.Extensions[*tagging.Classification](ctx)
	if err != nil {
		return nil, err
	}
	var declared []tagging.Classification
	for _, known := range native {
		declared = append(declared, *known)
	}
	contributed, err := module.Contributions(ctx, tagging.Classifiable)
	if err != nil {
		return nil, err
	}
	for _, contribution := range contributed {
		var known tagging.Classification
		if err := payload.DecodeValues(contribution.Data, &known, "classifiable contribution"); err != nil {
			slog.WarnContext(ctx, "ignoring an invalid classifiable contribution", "name", contribution.Name, "error", err)
			continue
		}
		declared = append(declared, known)
	}
	return declared, nil
}

func classificationsOf(ctx context.Context, kind string) ([]tagging.Classification, error) {
	declared, err := classifications(ctx)
	return slices.DeleteFunc(declared, func(known tagging.Classification) bool { return known.Entity != kind }), err
}

func idsIn(value any) []string {
	written, _ := value.([]any)
	if texts, ok := value.([]string); ok {
		for _, text := range texts {
			written = append(written, text)
		}
	}
	var ids []string
	for _, item := range written {
		text, _ := item.(string)
		if id, valid := clock.ParseID(text); valid && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func keepKnownTerms(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	declared, err := classificationsOf(ctx, draft.Entity.Type)
	if err != nil {
		return err
	}
	for _, known := range declared {
		value, given := draft.Values[known.Field]
		if _, list := value.([]any); !given || !list {
			continue
		}
		ids := idsIn(value)
		found, err := tagsByID(ctx, tx, ids)
		if err != nil {
			return err
		}
		kept := []any{}
		for _, id := range ids {
			if found[id] != nil {
				kept = append(kept, id)
			}
		}
		draft.Values[known.Field] = kept
	}
	return nil
}

func checkVocabularies(ctx context.Context, tx *database.Tx, write *record.Write) error {
	declared, err := classificationsOf(ctx, write.Entity.Type)
	if err != nil {
		return err
	}
	for _, known := range declared {
		if write.Changed(known.Field) == nil {
			continue
		}
		ids := idsIn(write.Values[known.Field])
		found, err := tagsByID(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			tag := found[id]
			if tag == nil || slices.Contains(known.Vocabularies, tag.Vocabulary) {
				continue
			}
			refused := fault.Field(tag.Name+" cannot be selected here", known.Field, tag.Name+" belongs to a vocabulary this record does not use")
			refused.Code = CodeNotAllowed
			return refused
		}
	}
	return nil
}

func classifiedWith(ctx context.Context, tagID string) (map[string]int64, error) {
	declared, err := classifications(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	ctx = access.With(ctx, access.System())
	uses := map[string]int64{}
	for _, known := range declared {
		entity := registry.Find(known.Entity)
		if entity == nil {
			continue
		}
		var selected []query.Filter
		for _, name := range []string{known.Field, pointed(known.Published)} {
			if entity.Field(name) != nil {
				selected = append(selected, *query.Where(name, query.In, []any{tagID}))
			}
		}
		if len(selected) == 0 {
			continue
		}
		_, total, err := query.List(ctx, entity, &query.Query{Filter: query.Or(selected...), Archived: query.WithArchived, Limit: 1})
		if err != nil {
			return nil, err
		}
		if total > 0 {
			uses[known.Entity] += int64(total)
		}
	}
	return uses, nil
}

func inform(written any) json.RawMessage {
	content, err := json.Marshal(written)
	if err != nil {
		panic(fmt.Sprintf("tagging: %v", err))
	}
	return content
}
