package records

import (
	"cmp"
	"context"
	"maps"
	"reflect"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

type Input struct {
	Values   record.Values
	Custom   record.Values
	Links    record.Values
	Expected *time.Time
	ID       string
	Extra    any
	Derived  bool
}

func InputFrom(body record.Values) (*Input, error) {
	values := maps.Clone(body)
	if values == nil {
		values = record.Values{}
	}
	expected, err := versionOf(values)
	if err != nil {
		return nil, err
	}
	custom := record.Values{}
	if written, given := values[fields.CustomPrefix]; given {
		known, ok := written.(record.Values)
		if !ok {
			return nil, fault.New(fault.Validation, "", "custom_fields must be an object")
		}
		custom = known
		delete(values, fields.CustomPrefix)
	}
	return &Input{Values: values, Custom: custom, Expected: expected}, nil
}

type writing struct {
	*Input
	kind     *Kind
	set      *fields.Set
	draft    *record.Draft
	before   record.Values
	provided []string
	stored   record.WriteHook
	problems fault.Problems
}

func Create(ctx context.Context, entity *record.Entity, input *Input) (id string, err error) {
	err = inTransaction(ctx, func(tx *database.Tx) error {
		write, err := CreateIn(ctx, tx, entity, input)
		if err == nil {
			id = write.Record.ID
		}
		return err
	})
	return id, err
}

func Update(ctx context.Context, entity *record.Entity, id string, input *Input) error {
	return inTransaction(ctx, func(tx *database.Tx) error {
		_, err := ChangeIn(ctx, tx, entity, id, input)
		return hidden(ctx, tx, entity, id, err)
	})
}

func inTransaction(ctx context.Context, work func(*database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func UpdateIn(ctx context.Context, tx *database.Tx, entity *record.Entity, id string, body record.Values) error {
	input, err := InputFrom(body)
	if err == nil {
		_, err = ChangeIn(ctx, tx, entity, id, input)
	}
	return err
}

func CreateIn(ctx context.Context, tx *database.Tx, entity *record.Entity, input *Input) (*record.Write, error) {
	kind, err := kindOf(entity)
	if err == nil && !input.Derived {
		kind, err = allowed(ctx, entity, entity.Create)
	}
	if err != nil {
		return nil, err
	}
	return save(ctx, tx, kind, input, &record.Draft{
		Entity: entity, Record: entity.Ref(cmp.Or(input.ID, clock.NewID())), Mode: record.Creating, Values: record.Values{},
		Custom: input.Custom, Links: input.Links, Extra: input.Extra,
	})
}

func ChangeIn(ctx context.Context, tx *database.Tx, entity *record.Entity, id string, input *Input) (*record.Write, error) {
	kind, err := allowed(ctx, entity, entity.Update)
	if err != nil {
		return nil, err
	}
	before, err := changeable(ctx, tx, kind, entity, entity.Update, id)
	if err != nil {
		return nil, err
	}
	if err := checkVersion(input.Expected, before); err != nil {
		return nil, err
	}
	return save(ctx, tx, kind, input, &record.Draft{
		Entity: entity, Record: before.Record, Mode: record.Updating, Before: before, Values: maps.Clone(before.Values),
		Custom: input.Custom, Links: input.Links, Extra: input.Extra,
	})
}

func allowed(ctx context.Context, entity *record.Entity, permission access.Permission) (*Kind, error) {
	kind, err := kindOf(entity)
	if err != nil {
		return nil, err
	}
	if permission == "" {
		return nil, Unsupported(entity, "generic writes without a declared permission")
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return kind, kind.require(scope, permission)
}

func changeable(ctx context.Context, tx *database.Tx, kind *Kind, entity *record.Entity, permission access.Permission, written string) (*record.Snapshot, error) {
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, kind.missing()
	}
	if visible, err := passes(ctx, entity, entity.Read, func() (bool, error) { return query.Visible(ctx, tx, entity, id) }); err != nil {
		return nil, err
	} else if !visible {
		return nil, kind.missing()
	}
	before, err := capture(ctx, tx, entity, id, live(entity)+locking)
	if err != nil {
		return nil, err
	}
	if before == nil {
		return nil, kind.missing()
	}
	if permission == entity.Read {
		return before, nil
	}
	if reachable, err := passes(ctx, entity, permission, func() (bool, error) { return Reachable(ctx, tx, entity, permission, id, "") }); err != nil {
		return nil, err
	} else if !reachable {
		return nil, kind.denied(entity, permission)
	}
	return before, nil
}

func passes(ctx context.Context, entity *record.Entity, permission access.Permission, check func() (bool, error)) (bool, error) {
	if free, err := query.Unrestricted(ctx, entity, permission); free || err != nil {
		return free, err
	}
	return check()
}

func live(entity *record.Entity) string {
	if entity.DeletedColumn == "" {
		return ""
	}
	return " AND " + database.Column("r", entity.DeletedColumn) + " IS NULL"
}

func outside(entity *record.Entity) error {
	message := "you are not allowed to change this record"
	if entity.Generic {
		message = "record is outside the mutation scope"
	}
	return fault.New(fault.Forbidden, access.CodePermissionDenied, message)
}

func save(ctx context.Context, tx *database.Tx, kind *Kind, input *Input, draft *record.Draft) (*record.Write, error) {
	set, err := fields.Visible(ctx, draft.Entity)
	if err != nil {
		return nil, err
	}
	w := &writing{Input: input, kind: kind, set: set, draft: draft, before: record.Values{}}
	if draft.Before != nil {
		w.before = draft.Before.Values
	}
	if err := w.accept(ctx); err != nil {
		return nil, err
	}
	if err := Saving(ctx, tx, draft); err != nil {
		return nil, err
	}
	if err := w.normalize(ctx, tx); err != nil {
		return nil, err
	}
	custom, err := w.prepareCustom(ctx, tx)
	if err != nil {
		return nil, err
	}
	return w.store(ctx, tx, custom)
}

func (w *writing) accept(ctx context.Context) error {
	entity := w.draft.Entity
	w.provided = slices.Sorted(maps.Keys(w.Values))
	for _, key := range w.provided {
		if known := entity.Field(key); known == nil || !known.Writable() {
			return fault.Field(w.kind.Invalid, key, "unknown or read-only system field")
		}
	}
	maps.Copy(w.draft.Values, w.Values)
	scope, err := access.From(ctx)
	if err != nil || w.draft.Mode != record.Creating || scope.IsSystem() || entity.OwnerColumn == "" || entity.Has(record.OwnerAssignedLater) {
		return err
	}
	owner := entity.OwnerKey()
	if _, given := w.draft.Values[owner]; !given && entity.Field(owner) != nil {
		w.draft.Values[owner] = scope.UserID
	}
	return nil
}

func (w *writing) normalize(ctx context.Context, tx *database.Tx) error {
	references := map[string][]string{}
	for index := range w.set.Fields {
		known := &w.set.Fields[index]
		if known.System == nil || !known.System.Writable() || keeps(w.draft.Entity, known.Key) || slices.Contains(w.kind.Resolved, known.Key) {
			continue
		}
		value, given := w.draft.Values[known.Key]
		if !given && w.draft.Mode == record.Creating && known.Config.Default != nil {
			value = known.Config.Default
		}
		unchanged := w.draft.Mode == record.Updating && reflect.DeepEqual(value, w.before[known.Key])
		if unchanged {
			continue
		}
		parsed, err := w.kind.parse(known, value)
		switch {
		case err != nil:
			w.problems.Check(known.Key, w.problem(known, err))
		case parsed == nil && known.Required:
			w.problems.Check(known.Key, field.Required)
		default:
			w.draft.Values[known.Key] = parsed
			if target := referenced(known); target != "" && parsed != nil {
				references[target] = append(references[target], known.Key)
			}
		}
	}
	if w.kind.Prepare != nil {
		stored, err := w.kind.Prepare(ctx, tx, w.draft, &w.problems)
		if err != nil {
			return err
		}
		w.stored = stored
	}
	if w.draft.Entity.Generic {
		if err := w.kind.worded(w.problems).Failure(w.kind.Invalid); err != nil {
			return err
		}
	}
	if err := w.checkReferences(ctx, tx, references); err != nil {
		return err
	}
	return w.checkAccess(ctx)
}

func (w *writing) problem(known *fields.Resolved, err error) string {
	named := map[field.Type]string{field.User: "must be a user id", field.Record: "must be a record id"}[known.Type]
	if named == "" || w.draft.Entity.Generic || err.Error() != field.InvalidReference {
		return err.Error()
	}
	return named
}

func (w *writing) failure() error {
	w.kind.sort(w.problems)
	return w.kind.worded(w.problems).Failure(w.kind.Invalid)
}

func referenced(known *fields.Resolved) string {
	switch known.Type {
	case field.User, field.Team:
		return string(known.Type)
	case field.Record:
		return known.System.Config.Target
	}
	return ""
}

func (w *writing) checkReferences(ctx context.Context, tx *database.Tx, references map[string][]string) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	for _, target := range slices.Sorted(maps.Keys(references)) {
		keys := references[target]
		if target == string(field.User) {
			keys = slices.DeleteFunc(keys, func(key string) bool { return w.draft.Values[key] == scope.UserID })
		}
		ids := make([]string, len(keys))
		for index, key := range keys {
			ids[index], _ = w.draft.Values[key].(string)
		}
		found, err := fields.Existing(ctx, tx, target, ids)
		if err != nil && !w.draft.Entity.Generic && fault.Is(err, access.CodePermissionDenied) {
			err = nil
		}
		if err != nil {
			return err
		}
		for index, key := range keys {
			if slices.Contains(found, ids[index]) {
				continue
			}
			if w.draft.Entity.Generic {
				return fault.Field("invalid reference", key, "referenced record is unavailable")
			}
			w.problems.Check(key, field.ReferenceNotFound)
		}
	}
	return nil
}

func (w *writing) checkAccess(ctx context.Context) error {
	if w.Derived {
		return nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	policy, err := fields.PolicyFor(ctx, scope, w.draft.Entity)
	if err != nil || !policy.Restricts() {
		return err
	}
	return policy.CheckWrites(w.provided, w.authored())
}

func (w *writing) authored() []change.Field {
	return slices.DeleteFunc(w.changes(w.draft.Values), func(changed change.Field) bool {
		return slices.Contains(w.kind.Computed, changed.Field) && !slices.Contains(w.provided, changed.Field)
	})
}

func (w *writing) prepareCustom(ctx context.Context, tx *database.Tx) (*fields.Prepared, error) {
	if !w.draft.Entity.Generic && !w.kind.Together && len(w.problems) > 0 {
		return nil, w.failure()
	}
	var current record.Values
	if w.draft.Before != nil {
		current = w.draft.Before.Custom
	}
	prepared, err := fields.Prepare(ctx, tx, &fields.Input{
		Entity: w.draft.Entity, Record: w.draft.Record, Mode: w.draft.Mode,
		Values: w.draft.Custom, Current: current, System: w.draft.Values,
	})
	if err != nil || !w.kind.Together {
		return prepared, err
	}
	if w.problems = append(w.problems, prepared.Problems...); len(w.problems) > 0 {
		return nil, w.failure()
	}
	return prepared, nil
}

func (w *writing) changes(values record.Values) []change.Field {
	return Between(w.draft.Entity, w.before, values)
}

func (w *writing) store(ctx context.Context, tx *database.Tx, custom *fields.Prepared) (*record.Write, error) {
	entity, native := w.draft.Entity, !w.draft.Entity.Generic
	if err := custom.Failure(); err != nil {
		return nil, err
	}
	write := &record.Write{Entity: entity, Record: w.draft.Record, Mode: w.draft.Mode, Values: w.draft.Values, Extra: w.draft.Extra, Events: w.draft.Events}
	if native && write.Mode == record.Updating && w.stored == nil && len(w.changes(w.draft.Values)) == 0 && custom.Empty() {
		return write, nil
	}
	if w.kind.Storing != nil {
		if err := w.kind.Storing(ctx, tx, w.draft); err != nil {
			return nil, err
		}
	}
	var extra map[string]any
	if w.kind.Columns != nil {
		extra = w.kind.Columns(ctx, w.draft, custom.Changes())
	}
	if err := writeRow(ctx, tx, w.draft, extra); err != nil {
		return nil, err
	}
	if err := writeSides(ctx, tx, w.draft); err != nil {
		return nil, err
	}
	if err := custom.Store(ctx, tx); err != nil {
		return nil, err
	}
	persisted, err := Locked(ctx, tx, entity, write.Record.ID)
	if err != nil {
		return nil, err
	}
	if persisted == nil {
		return nil, fault.New(fault.Internal, "", "saved entity record is missing")
	}
	if err := w.announce(ctx, tx, write, persisted, custom.Changes()); err != nil || write.Then == nil {
		return write, err
	}
	return write, write.Then(ctx, tx, write)
}

func (w *writing) announce(ctx context.Context, tx *database.Tx, write *record.Write, persisted *record.Snapshot, custom []change.Field) error {
	write.Values = persisted.Values
	write.Changes = w.changes(persisted.Values)
	if err := fields.CheckManaged(ctx, write.Entity, w.provided, write.Changes); err != nil {
		return err
	}
	write.Changes = append(write.Changes, custom...)
	if w.stored != nil {
		if err := w.stored(ctx, tx, write); err != nil {
			return err
		}
	}
	if err := Validate(ctx, tx, write, persisted.Custom); err != nil {
		return err
	}
	if err := Saved(ctx, tx, write); err != nil {
		return err
	}
	verb := createdVerb
	if write.Mode == record.Updating {
		verb = updatedVerb
	}
	return Announce(ctx, tx, w.kind, verb, write)
}

func Announce(ctx context.Context, tx *database.Tx, kind *Kind, verb string, write *record.Write) error {
	if kind.Announce != nil && (verb == createdVerb || verb == updatedVerb) {
		return kind.Announce(ctx, tx, write)
	}
	mutation := change.Mutation{Record: &write.Record, Type: write.Entity.Events(verb), Payload: kind.payload(verb, write), Changes: write.Changes}
	if len(write.Events) == 0 {
		return change.Record(ctx, tx, mutation)
	}
	for _, event := range write.Events {
		mutation.Type = event
		if err := change.Publish(ctx, tx, mutation); err != nil {
			return err
		}
	}
	mutation.Type = write.Events[0]
	return change.Audit(ctx, tx, mutation)
}

var unaudited = []string{"created_at", versionField, "created_by"}

func Between(entity *record.Entity, before, after record.Values) []change.Field {
	names := maps.Clone(before)
	if names == nil {
		names = record.Values{}
	}
	maps.Copy(names, after)
	changes := []change.Field{}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if slices.Contains(unaudited, name) || keeps(entity, name) || reflect.DeepEqual(before[name], after[name]) {
			continue
		}
		if known := entity.Field(name); known != nil && known.Sensitive {
			changes = append(changes, change.Redacted(name))
			continue
		}
		changes = append(changes, change.Field{Field: name, Old: before[name], New: after[name]})
	}
	return changes
}

func ChangesPayload(changes []change.Field) any {
	return map[string]any{"changes": append([]change.Field{}, changes...)}
}
