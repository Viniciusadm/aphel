package settings

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/objects"
	"aphel/record"
	"aphel/tenant"
)

const (
	invalidRelationship = "invalid relationship"
	mostRelationships   = 200
	relatable           = "records.relatable"
)

type RelationshipView struct {
	ID          string              `json:"id"`
	Key         string              `json:"key"`
	InverseKey  string              `json:"inverse_key"`
	FromType    string              `json:"from_type"`
	ToType      string              `json:"to_type"`
	Cardinality objects.Cardinality `json:"cardinality"`
	FromLabel   string              `json:"from_label"`
	ToLabel     string              `json:"to_label"`
	Required    bool                `json:"required"`
	OnDelete    objects.OnDelete    `json:"on_delete"`
	Links       *int                `json:"link_count"`
	CreatedAt   clock.Moment        `json:"created_at"`
	UpdatedAt   clock.Moment        `json:"updated_at"`
}

type RelationshipRequest struct {
	Key         string  `json:"key"`
	InverseKey  string  `json:"inverse_key"`
	FromType    string  `json:"from_type"`
	ToType      string  `json:"to_type"`
	Cardinality string  `json:"cardinality"`
	FromLabel   string  `json:"from_label"`
	ToLabel     string  `json:"to_label"`
	Required    bool    `json:"required,default"`
	OnDelete    *string `json:"on_delete"`
}

type RelationshipChange struct {
	FromLabel *string `json:"from_label"`
	ToLabel   *string `json:"to_label"`
	Required  *bool   `json:"required"`
	OnDelete  *string `json:"on_delete"`
}

var relationships = &crud.Resource[objects.Relationship]{
	Table:   objects.Relationships,
	Type:    "relationship",
	Event:   "relationship",
	Payload: func(known *objects.Relationship) any { return map[string]any{"key": known.Key} },
	Save: func(ctx context.Context, tx *database.Tx, _ *objects.Relationship) error {
		return objects.Bump(ctx, tx)
	},
}

func viewOf(known *objects.Relationship, links *int) RelationshipView {
	return RelationshipView{
		known.ID, known.Key, known.InverseKey, known.FromType, known.ToType, known.Cardinality, known.FromLabel, known.ToLabel,
		known.Required, known.OnDelete, links, known.CreatedAt, known.UpdatedAt,
	}
}

func listRelationships(ctx context.Context, kind *string) ([]RelationshipView, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	known, err := objects.Relationships.Select(ctx, db, "ORDER BY created_at, id")
	if err != nil {
		return nil, err
	}
	manager := scope.Has(access.SettingsManage)
	var counts map[string]int
	if manager {
		if counts, err = counted(ctx, db, "SELECT relationship_id, COUNT(*) FROM record_relations GROUP BY relationship_id"); err != nil {
			return nil, err
		}
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	readable := func(kind string) bool {
		entity := registry.Find(kind)
		return entity != nil && scope.Has(entity.Read)
	}
	views := []RelationshipView{}
	for index := range known {
		relationship := &known[index]
		switch {
		case kind != nil && !relationship.Touches(*kind):
		case manager:
			total := counts[relationship.ID]
			views = append(views, viewOf(relationship, &total))
		case readable(relationship.FromType) && readable(relationship.ToType):
			views = append(views, viewOf(relationship, nil))
		}
	}
	return views, nil
}

func relatableType(registry *record.Registry, written, path string, problems *fault.Problems) *record.Entity {
	entity := registry.Find(strings.TrimSpace(written))
	if entity == nil || entity.Custom == nil && !entity.Has(relatable) {
		problems.Check(path, "must be a relatable record type or an active custom object")
		return nil
	}
	return entity
}

func checkFree(ctx context.Context, entity *record.Entity, key, path string, problems *fault.Problems) error {
	set, err := fields.All(ctx, entity)
	if err != nil {
		return err
	}
	if set.Find(key) != nil || entity.Field(key) != nil || entity.Relation(key) != nil {
		problems.Check(path, fmt.Sprintf("is already used by a field or relation of %s", entity.Type))
	}
	return nil
}

func onDelete(written string, problems *fault.Problems) objects.OnDelete {
	known := objects.OnDelete(strings.TrimSpace(written))
	if !known.Known() {
		problems.Check("on_delete", "must be restrict or unlink")
	}
	return known
}

func (r *RelationshipRequest) relationship(ctx context.Context) (*objects.Relationship, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	created := &objects.Relationship{ID: clock.NewID(), Required: r.Required, OnDelete: objects.Restrict, Cardinality: objects.Cardinality(strings.TrimSpace(r.Cardinality))}
	created.Key = relationKey(r.Key, "key", &problems)
	created.InverseKey = relationKey(r.InverseKey, "inverse_key", &problems)
	from := relatableType(registry, r.FromType, "from_type", &problems)
	to := relatableType(registry, r.ToType, "to_type", &problems)
	if !created.Cardinality.Known() {
		problems.Check("cardinality", "must be one_to_one, one_to_many or many_to_many")
	}
	if r.OnDelete != nil && strings.TrimSpace(*r.OnDelete) != "" {
		created.OnDelete = onDelete(*r.OnDelete, &problems)
	}
	created.FromLabel = label(r.FromLabel, "from_label", &problems)
	created.ToLabel = label(r.ToLabel, "to_label", &problems)
	if created.Key != "" && created.InverseKey != "" && from != nil && to != nil {
		created.FromType, created.ToType = from.Type, to.Type
		if from == to && created.Key == created.InverseKey {
			problems.Check("inverse_key", "must differ from key when both sides are the same record type")
		}
		if err := checkFree(ctx, from, created.Key, "key", &problems); err != nil {
			return nil, err
		}
		if err := checkFree(ctx, to, created.InverseKey, "inverse_key", &problems); err != nil {
			return nil, err
		}
	}
	return created, problems.Failure(invalidRelationship)
}

func createRelationship(ctx context.Context, request RelationshipRequest) (*RelationshipView, error) {
	db, err := administrator(ctx)
	if err != nil {
		return nil, err
	}
	created, err := request.relationship(ctx)
	if err != nil {
		return nil, err
	}
	total, err := database.First(ctx, db, func(row database.Row) (found struct{ all, same int }, err error) {
		return found, row.Scan(&found.all, &found.same)
	}, "SELECT COUNT(*), COALESCE(SUM(`key` = ?), 0) FROM relationship_definitions", created.Key)
	switch {
	case err != nil:
		return nil, err
	case total.same > 0:
		return nil, fault.Newf(fault.Conflict, "relationship_key_taken", "a relationship with the key %s already exists", created.Key)
	case total.all >= mostRelationships:
		return nil, fault.Newf(fault.Validation, "too_many_relationships", "an organization can have at most %d relationships", mostRelationships)
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	created.CreatedBy = &scope.UserID
	if err := relationships.Create(ctx, created); err != nil {
		return nil, err
	}
	view := viewOf(created, new(int))
	return &view, nil
}

func findRelationship(ctx context.Context, q database.Querier, key string) (*objects.Relationship, error) {
	known, err := objects.Relationships.First(ctx, q, "WHERE `key` = ?", strings.TrimSpace(key))
	if err == nil && known == nil {
		err = fault.New(fault.NotFound, "relationship_not_found", "relationship was not found")
	}
	return known, err
}

func updateRelationship(ctx context.Context, key string, expected *time.Time, request RelationshipChange) (*RelationshipView, error) {
	db, err := administrator(ctx)
	if err != nil {
		return nil, err
	}
	before, err := findRelationship(ctx, db, key)
	if err != nil {
		return nil, err
	}
	if err := relationships.CheckVersion(expected, before); err != nil {
		return nil, err
	}
	after := *before
	var problems fault.Problems
	if request.FromLabel != nil {
		after.FromLabel = label(*request.FromLabel, "from_label", &problems)
	}
	if request.ToLabel != nil {
		after.ToLabel = label(*request.ToLabel, "to_label", &problems)
	}
	if request.Required != nil {
		after.Required = *request.Required
	}
	if request.OnDelete != nil {
		after.OnDelete = onDelete(*request.OnDelete, &problems)
	}
	if err := problems.Failure(invalidRelationship); err != nil {
		return nil, err
	}
	links, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM record_relations WHERE relationship_id = ?", before.ID)
	if err != nil {
		return nil, err
	}
	if len(objects.Relationships.Changes(before, &after)) > 0 {
		err = relationships.Update(ctx, before, &after)
	}
	view := viewOf(&after, links)
	return &view, err
}

func dropRelationship(ctx context.Context, tx *database.Tx, known *objects.Relationship, counted bool) error {
	links, err := database.Exec(ctx, tx, "DELETE FROM record_relations WHERE relationship_id = ?", known.ID)
	if err != nil {
		return err
	}
	if err := objects.Relationships.Delete(ctx, tx, known); err != nil {
		return err
	}
	changes := objects.Relationships.Changes(known, nil)
	if counted {
		changes = append(changes, change.Field{Field: "links", Old: links})
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: relationships.Type, ID: known.ID}, Type: "relationship.deleted", Payload: relationships.Payload(known), Changes: changes,
	})
}

func removeRelationship(ctx context.Context, key string) error {
	db, err := administrator(ctx)
	if err != nil {
		return err
	}
	known, err := findRelationship(ctx, db, key)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := dropRelationship(ctx, tx, known, true); err != nil {
			return err
		}
		return objects.Bump(ctx, tx)
	})
}
