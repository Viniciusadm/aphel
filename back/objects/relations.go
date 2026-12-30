package objects

import (
	"context"
	"net/http"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

type RelationInfo struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	Target       string `json:"target_type"`
	Relationship string `json:"relationship_key"`
	Side         string `json:"side"`
	Single       bool   `json:"single"`
	Required     bool   `json:"required"`
	Readable     bool   `json:"readable"`
	Total        *int   `json:"total"`
}

type Related struct {
	ID    string  `json:"id"`
	Type  string  `json:"record_type"`
	Title *string `json:"title"`
}

func reference(kind, id string) map[string]any {
	return map[string]any{"record_type": kind, "record_id": id}
}

func (s *Schema) resolve(relation *record.Relation) *side {
	path := relation.Link()
	if path == nil {
		return nil
	}
	known := s.relationship(path.Relationship)
	if known == nil {
		return nil
	}
	return &side{known, path.Inverse}
}

type subject struct {
	db       *database.DB
	scope    *access.Scope
	registry *record.Registry
	schema   *Schema
	entity   *record.Entity
	id       string
}

func reachable(ctx context.Context, db *database.DB, entity *record.Entity, permission access.Permission, id string) (bool, error) {
	if permission == "" {
		return false, nil
	}
	found, err := records.Reachable(ctx, db, entity, permission, id, "")
	if fault.Forbids(err) {
		return false, nil
	}
	return found, err
}

func openRecord(ctx context.Context, kind, written string) (*subject, error) {
	known := &subject{}
	var err error
	if known.registry, err = module.Registry(ctx); err != nil {
		return nil, err
	}
	if known.entity, err = known.registry.Require(strings.TrimSpace(kind)); err != nil {
		return nil, err
	}
	inaccessible := fault.New(fault.Forbidden, "record_not_accessible", "the record does not exist or you cannot access it")
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, inaccessible
	}
	known.id = id
	if known.scope, err = access.From(ctx); err != nil {
		return nil, err
	}
	if err := known.scope.Require(known.entity.Read); err != nil {
		return nil, err
	}
	if known.schema, err = SchemaOf(ctx); err != nil {
		return nil, err
	}
	if known.db, err = tenant.DB(ctx); err != nil {
		return nil, err
	}
	if found, err := reachable(ctx, known.db, known.entity, known.entity.Read, id); err != nil {
		return nil, err
	} else if !found {
		return nil, inaccessible
	}
	return known, nil
}

func (s *subject) side(key string) (*side, *record.Entity, error) {
	if relation := s.entity.Relation(strings.TrimSpace(key)); relation != nil {
		if end := s.schema.resolve(relation); end != nil {
			target, err := s.registry.Require(end.target())
			return end, target, err
		}
	}
	return nil, nil, fault.New(fault.NotFound, "relation_not_found", "relation was not found on this record type")
}

func (s *subject) linked(q *database.Statement, end *side, target *record.Entity, visible access.Visibility) {
	from, to := end.ends("from_id", "to_id")
	q.Add(" FROM record_relations l JOIN "+database.Quote(target.Table)+" t ON t.id = l."+to+" WHERE l.relationship_id = ? AND l."+from+" = ? AND ", end.ID, s.id)
	target.Live(q, s.scope, visible, "t")
}

func relationsOf(ctx context.Context, kind, written string) ([]RelationInfo, error) {
	s, err := openRecord(ctx, kind, written)
	if err != nil {
		return nil, err
	}
	found := []RelationInfo{}
	var counted []int
	counts := database.NewStatement("SELECT 0")
	for index := range s.entity.Relations {
		relation := &s.entity.Relations[index]
		end := s.schema.resolve(relation)
		if end == nil {
			continue
		}
		target, err := s.registry.Require(end.target())
		if err != nil {
			return nil, err
		}
		visible, denied := s.scope.Visible(target.Read)
		if denied == nil {
			counts.Add(", (SELECT COUNT(*)")
			s.linked(counts, end, target, visible)
			counts.Add(")")
			counted = append(counted, len(found))
		}
		found = append(found, RelationInfo{
			Key: relation.Key, Label: relation.Labels.Text(), Target: relation.Target, Relationship: end.Key, Side: end.name(), Single: end.single(),
			Required: end.Required && end.inverse, Readable: denied == nil,
		})
	}
	if len(counted) == 0 {
		return found, nil
	}
	totals := make([]int, len(counted)+1)
	if _, err := database.SelectFirst(ctx, s.db, func(row database.Row) (bool, error) {
		targets := make([]any, len(totals))
		for index := range totals {
			targets[index] = &totals[index]
		}
		return true, row.Scan(targets...)
	}, counts); err != nil {
		return nil, err
	}
	for index, at := range counted {
		found[at].Total = &totals[index+1]
	}
	return found, nil
}

func related(ctx context.Context, kind, written, key string, page httpapi.Page) ([]Related, int, error) {
	s, err := openRecord(ctx, kind, written)
	if err != nil {
		return nil, 0, err
	}
	end, target, err := s.side(key)
	if err != nil {
		return nil, 0, err
	}
	visible, err := s.scope.Visible(target.Read)
	if err != nil {
		return nil, 0, err
	}
	count := database.NewStatement("SELECT COUNT(*)")
	s.linked(count, end, target, visible)
	total, err := database.SelectFirst(ctx, s.db, database.Value[int], count)
	if err != nil {
		return nil, 0, err
	}
	title := "NULL"
	if known := target.Field(target.Title); known != nil {
		title = "COALESCE(" + known.Expression("t") + ", '')"
	}
	list := database.NewStatement("SELECT t.id, " + title)
	s.linked(list, end, target, visible)
	list.Add(" ORDER BY l.created_at DESC, t.id DESC LIMIT ? OFFSET ?", page.Size, page.Offset())
	found, err := database.Select(ctx, s.db, func(row database.Row) (Related, error) {
		known := Related{Type: target.Type}
		return known, row.Scan(&known.ID, &known.Title)
	}, list)
	return append([]Related{}, found...), *total, err
}

func joining(r *http.Request, writtenTarget string, linked bool) (done bool, err error) {
	return join(r.Context(), r.PathValue("record_type"), r.PathValue("record_id"), r.PathValue("relation"), writtenTarget, linked)
}

func Link(ctx context.Context, from change.Ref, relation, target string) error {
	_, err := join(ctx, from.Type, from.ID, relation, target, true)
	return err
}

func join(ctx context.Context, kind, id, relation, writtenTarget string, linked bool) (done bool, err error) {
	s, err := openRecord(ctx, kind, id)
	if err != nil {
		return false, err
	}
	end, target, err := s.side(relation)
	if err != nil {
		return false, err
	}
	if allowed, err := reachable(ctx, s.db, s.entity, s.entity.Update, s.id); err != nil {
		return false, err
	} else if !allowed {
		return false, fault.New(fault.Forbidden, access.CodePermissionDenied, "you are not allowed to change this record")
	}
	unknown := fault.New(fault.NotFound, "linked_record_not_found", "linked record was not found")
	targetID, ok := clock.ParseID(writtenTarget)
	if !ok {
		return false, unknown
	}
	if visible, err := reachable(ctx, s.db, target, target.Read, targetID); err != nil {
		return false, err
	} else if !visible {
		return false, unknown
	}
	from, to := end.ends(s.id, targetID)
	apply := remove
	if linked {
		apply = add
	}
	err = s.db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if done, err = apply(ctx, tx, end, target, from, to); err != nil || !done {
			return err
		}
		return s.announce(ctx, tx, end, linked, targetID)
	})
	return done, err
}

func (s *subject) announce(ctx context.Context, tx *database.Tx, end *side, linked bool, target string) error {
	event, known := "record.linked", reference(end.target(), target)
	changed := change.Field{Field: "relations." + end.key(), New: known}
	if !linked {
		event, changed.Old, changed.New = "record.unlinked", known, nil
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: s.entity.Type, ID: s.id}, Type: event,
		Payload: map[string]any{"relationship": end.Key, "relation": end.key(), "side": end.name(), "target": known},
		Changes: []change.Field{changed},
	})
}

func add(ctx context.Context, tx *database.Tx, end *side, _ *record.Entity, from, to string) (bool, error) {
	if full, err := occupied(ctx, tx, end.Relationship, from, to); err != nil {
		return false, err
	} else if full {
		return false, fault.Newf(fault.Conflict, "relation_limit_reached", "the %s relationship allows a single linked record on this side", end.Cardinality)
	}
	return insertLink(ctx, tx, end.ID, from, to, clock.Now())
}

func remove(ctx context.Context, tx *database.Tx, end *side, target *record.Entity, from, to string) (bool, error) {
	if end.Required {
		remaining, err := locked(ctx, tx, side{end.Relationship, true}, to)
		if err != nil {
			return false, err
		}
		registry, err := module.Registry(ctx)
		if err != nil {
			return false, err
		}
		if owner := registry.Find(end.ToType); owner != nil && owner.Custom != nil && remaining <= 1 {
			return false, fault.Newf(fault.Conflict, "relation_required", "%s requires at least one linked record", end.ToLabel)
		}
	}
	removed, err := database.Exec(ctx, tx, "DELETE FROM record_relations WHERE relationship_id = ? AND from_id = ? AND to_id = ?", end.ID, from, to)
	return removed > 0, err
}

func locked(ctx context.Context, tx *database.Tx, end side, id string) (int, error) {
	column, _ := end.ends("from_id", "to_id")
	held, err := database.All(ctx, tx, database.Value[string], "SELECT "+column+" FROM record_relations WHERE relationship_id = ? AND "+column+" = ? FOR UPDATE", end.ID, id)
	return len(held), err
}

func occupied(ctx context.Context, tx *database.Tx, relationship *Relationship, from, to string) (bool, error) {
	for _, end := range relationship.sides() {
		if !end.single() {
			continue
		}
		held, _ := end.ends(from, to)
		if count, err := locked(ctx, tx, end, held); err != nil || count > 0 {
			return count > 0, err
		}
	}
	return false, nil
}

var Hooks = &record.Hooks{
	Deleting: func(ctx context.Context, tx *database.Tx, entity *record.Entity, record change.Ref) error {
		blocking, err := blockers(ctx, tx, record)
		if err != nil || len(blocking) == 0 {
			return err
		}
		return fault.Newf(fault.Conflict, "record_has_relations", "the record still has linked records that block its deletion: %s", strings.Join(blocking, ", "))
	},
	Deleted: func(ctx context.Context, tx *database.Tx, entity *record.Entity, record change.Ref) error {
		if entity.Storage != dynamic {
			return nil
		}
		_, err := database.Exec(ctx, tx, "DELETE FROM record_relations WHERE (from_id = ? OR to_id = ?)", record.ID, record.ID)
		return err
	},
}

const dynamic = record.Dynamic

func blockers(ctx context.Context, tx *database.Tx, subject change.Ref) ([]string, error) {
	schema, err := SchemaOf(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var labels []string
	for index := range schema.Relationships {
		known := &schema.Relationships[index]
		target := registry.Find(known.ToType)
		if known.FromType != subject.Type || known.OnDelete != Restrict || target == nil {
			continue
		}
		live := ""
		if target.DeletedColumn != "" {
			live = " AND " + database.Column("t", target.DeletedColumn) + " IS NULL"
		}
		held, err := database.First(ctx, tx, database.Value[string], "SELECT l.to_id FROM record_relations l JOIN "+database.Quote(target.Table)+
			" t ON t.id = l.to_id"+live+" WHERE l.relationship_id = ? AND l.from_id = ? LIMIT 1", known.ID, subject.ID)
		if err != nil {
			return nil, err
		}
		if held != nil {
			labels = append(labels, known.FromLabel)
		}
	}
	return labels, nil
}
