package tagging

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/tagging"
	"aphel/crud"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

type Tag struct {
	ID           string       `json:"id" db:"id,key"`
	VocabularyID string       `json:"-" db:"vocabulary_id,fixed"`
	Vocabulary   string       `json:"vocabulary" db:"vocabulary" read:"(SELECT v.key FROM tag_vocabularies v WHERE v.id = tags.vocabulary_id)"`
	Color        string       `json:"color" db:"color,audit"`
	Name         string       `json:"name" db:"name,audit"`
	ParentID     *string      `json:"parent_id" db:"parent_id,audit"`
	RecordTypes  []string     `json:"record_types" db:"record_types,audit"`
	Slug         *string      `json:"slug" db:"slug,audit"`
	Usage        int64        `json:"usage_count" db:"usage_count" read:"(SELECT COUNT(*) FROM taggings g WHERE g.tag_id = tags.id)"`
	CreatedBy    *string      `json:"created_by" db:"created_by,fixed"`
	CreatedAt    clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt    clock.Moment `json:"updated_at" db:"updated_at"`
}

type Vocabulary struct {
	ID           string       `json:"id" db:"id,key"`
	Key          string       `json:"key" db:"key,fixed,audit"`
	Name         string       `json:"name" db:"name,audit"`
	Hierarchical bool         `json:"hierarchical" db:"hierarchical,audit"`
	Public       bool         `json:"public" db:"public,audit"`
	CreatedAt    clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt    clock.Moment `json:"updated_at" db:"updated_at"`
}

var tags = &crud.Resource[Tag]{
	Table:   table.New[Tag]("tags"),
	Type:    "tagging.tag",
	Event:   "tag",
	Payload: func(tag *Tag) any { return map[string]any{"name": tag.Name, "color": tag.Color} },
}

var vocabularies = &crud.Resource[Vocabulary]{
	Table: table.New[Vocabulary]("tag_vocabularies"),
	Type:  "tagging.vocabulary",
	Event: "tag_vocabulary",
	Payload: func(vocabulary *Vocabulary) any {
		return map[string]any{"key": vocabulary.Key, "name": vocabulary.Name}
	},
}

func findTag(ctx context.Context, written string) (*Tag, error) {
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, tagNotFound()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	tag, err := tags.Table.Find(ctx, db, id)
	if err == nil && tag == nil {
		err = tagNotFound()
	}
	return tag, err
}

func termsOf(ctx context.Context, vocabularyID string) ([]Tag, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return tags.Table.Select(ctx, db, "WHERE vocabulary_id = ? ORDER BY name, id", vocabularyID)
}

func tagsByAge(ctx context.Context, general bool) ([]Tag, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if general {
		return tags.Table.Select(ctx, db, "WHERE vocabulary_id = (SELECT v.id FROM tag_vocabularies v WHERE v.`key` = ?) ORDER BY created_at, id", generalVocabulary)
	}
	return tags.Table.Select(ctx, db, "ORDER BY created_at, id")
}

type taken struct{ name, slug bool }

func findTaken(ctx context.Context, tag *Tag, slug string) (taken, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return taken{}, err
	}
	found, err := database.First(ctx, db, func(row database.Row) (found taken, err error) {
		return found, row.Scan(&found.name, &found.slug)
	}, "SELECT EXISTS(SELECT 1 FROM tags WHERE vocabulary_id = ? AND name = ? AND id <> ?), EXISTS(SELECT 1 FROM tags WHERE vocabulary_id = ? AND slug = ? AND id <> ?)",
		tag.VocabularyID, tag.Name, tag.ID, tag.VocabularyID, slug, tag.ID)
	if err != nil {
		return taken{}, err
	}
	return *found, nil
}

func similarSlugs(ctx context.Context, vocabularyID, base string) (map[string]bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, database.Value[string],
		"SELECT slug FROM tags WHERE vocabulary_id = ? AND (slug = ? OR slug LIKE ?)", vocabularyID, base, base+"-%")
	used := map[string]bool{}
	for _, slug := range found {
		used[slug] = true
	}
	return used, err
}

func countTags(ctx context.Context) (int, error) {
	return count(ctx, "SELECT COUNT(*) FROM tags")
}

func countChildren(ctx context.Context, tagID string) (int, error) {
	return count(ctx, "SELECT COUNT(*) FROM tags WHERE parent_id = ?", tagID)
}

func count(ctx context.Context, statement string, arguments ...any) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	found, err := database.First(ctx, db, database.Value[int], statement, arguments...)
	if err != nil {
		return 0, err
	}
	return *found, nil
}

func removeTaggings(tag *Tag, except []string) crud.Step {
	return func(ctx context.Context, tx *database.Tx) ([]change.Field, error) {
		statement := database.NewStatement("DELETE FROM taggings WHERE tag_id = ?", tag.ID)
		if len(except) > 0 {
			statement.Add(" AND record_type NOT IN ").AddList(except)
		}
		removed, err := database.Run(ctx, tx, statement)
		tag.Usage = max(tag.Usage-removed, 0)
		if removed == 0 && len(except) > 0 {
			return nil, err
		}
		return []change.Field{{Field: "taggings", Old: removed}}, err
	}
}

func listVocabularies(ctx context.Context) ([]Vocabulary, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return vocabularies.Table.Select(ctx, db, "ORDER BY name, id")
}

func findVocabularyKey(ctx context.Context, key string) (*Vocabulary, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return vocabularies.Table.First(ctx, db, "WHERE `key` = ?", key)
}

type labelled struct {
	recordID string
	tag      tagging.TagSummary
}

func summariesOf(ctx context.Context, kind string, ids []string) ([]labelled, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, func(row database.Row) (found labelled, err error) {
		return found, row.Scan(&found.recordID, &found.tag.ID, &found.tag.Name, &found.tag.Color)
	}, database.NewStatement("SELECT g.record_id, t.id, t.name, t.color FROM taggings g JOIN tags t ON t.id = g.tag_id WHERE g.record_type = ? AND g.record_id IN ", kind).
		AddList(ids).Add(" ORDER BY t.name, t.id"))
}

func addTagging(ctx context.Context, tx *database.Tx, tag *Tag, record change.Ref) (bool, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return false, err
	}
	added, err := database.Exec(ctx, tx, "INSERT IGNORE INTO taggings (tag_id, record_type, record_id, created_by, created_at) VALUES (?, ?, ?, ?, ?)",
		tag.ID, record.Type, record.ID, scope.UserID, clock.Now())
	return added > 0, err
}

func removeTagging(ctx context.Context, tx *database.Tx, tag *Tag, record change.Ref) (bool, error) {
	removed, err := database.Exec(ctx, tx, "DELETE FROM taggings WHERE tag_id = ? AND record_type = ? AND record_id = ?", tag.ID, record.Type, record.ID)
	return removed > 0, err
}
