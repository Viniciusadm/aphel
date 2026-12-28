package duplicates

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/leads"
	"aphel/contracts/merges"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

type mergeRequest struct {
	RecordType string            `json:"record_type"`
	Primary    string            `json:"primary_id"`
	Duplicate  string            `json:"duplicate_id"`
	Fields     map[string]string `json:"fields,default"`
}

type mergeOutcome struct {
	RecordType string           `json:"record_type"`
	Survivor   string           `json:"survivor_id"`
	Merged     string           `json:"merged_id"`
	Moved      map[string]int64 `json:"moved"`
}

type merging struct {
	*kind
	owner              merges.Owner
	set                *fields.Set
	primary, duplicate string
	expected           *time.Time
	read               map[string]*clock.Moment
	choices            map[string]bool
	updates, protected record.Values
	at                 time.Time
	name               string
	stage              *string
	staged             bool
	history            leads.MergeHistory
	moved              map[string]int64
}

func (k *kind) mergeKeys(ctx context.Context) ([]string, error) {
	owner, err := merges.OwnerOf(ctx, k.Type)
	if err != nil {
		return nil, err
	}
	if owner != nil {
		return owner.Fields(), nil
	}
	var keys []string
	for _, known := range k.mergeable() {
		keys = append(keys, known.Key)
	}
	return keys, nil
}

func (m *merging) missing() error {
	if m.owner != nil {
		return m.owner.Missing()
	}
	return fault.New(fault.NotFound, "record_not_found", "the record was not found")
}

func merge(ctx context.Context, sent *mergeRequest, expected *time.Time) (*mergeOutcome, error) {
	known, err := requireKind(ctx, sent.RecordType)
	if err != nil {
		return nil, err
	}
	for _, permission := range []access.Permission{known.Update, known.Delete} {
		if err := access.Require(ctx, permission); err != nil {
			return nil, err
		}
	}
	m := &merging{kind: known, expected: expected}
	if m.owner, err = merges.OwnerOf(ctx, known.Type); err != nil {
		return nil, err
	}
	var valid [2]bool
	m.primary, valid[0] = clock.ParseID(strings.TrimSpace(sent.Primary))
	m.duplicate, valid[1] = clock.ParseID(strings.TrimSpace(sent.Duplicate))
	switch {
	case !valid[0] || !valid[1]:
		return nil, m.missing()
	case m.primary == m.duplicate:
		return nil, fault.New(fault.Validation, "merge_same_record", "a record cannot be merged into itself")
	}
	if m.set, err = fields.Visible(ctx, known.Entity); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if m.read, err = known.versions(ctx, db, []string{m.primary, m.duplicate}, ""); err != nil {
		return nil, err
	}
	if current := m.read[m.primary]; current != nil {
		if err := crud.CheckVersion(expected, current.Time); err != nil {
			return nil, err
		}
	}
	if m.owner == nil && !dynamic(known.Entity) {
		return nil, fault.New(fault.Validation, "", "this record owner does not support merging")
	}
	if err := m.run(ctx, db, sent.Fields); err != nil {
		return nil, err
	}
	return &mergeOutcome{known.Type, m.primary, m.duplicate, m.moved}, nil
}

func (m *merging) run(ctx context.Context, db *database.DB, sides map[string]string) error {
	var native merges.Prepared
	var custom *copied
	var err error
	if m.owner == nil {
		if custom, err = m.load(ctx); err != nil {
			return err
		}
	}
	if err := m.plan(ctx, db, sides); err != nil {
		return err
	}
	if m.owner == nil {
		custom.choose(m)
	} else if native, err = m.owner.Prepare(ctx, m.primary, m.duplicate, m.choices); err != nil {
		return err
	} else {
		m.name = native.DuplicateName()
	}
	m.at = clock.Now()
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := m.lock(ctx, tx); err != nil {
			return err
		}
		var before, after any
		if native != nil {
			before = native.Before()
			after, err = native.Apply(ctx, tx, m.at)
		} else {
			before, after = custom.primary, custom.merged
			err = m.copyColumns(ctx, tx, custom.columns)
		}
		if err != nil {
			return err
		}
		if err := m.retire(ctx, tx); err != nil {
			return err
		}
		values, err := valuesOf(after)
		if err != nil {
			return err
		}
		written, err := m.storeCustom(ctx, tx, values)
		if err != nil {
			return err
		}
		if native != nil {
			if err := native.Persist(ctx, tx, m.at); err != nil {
				return err
			}
		}
		changes, err := change.Between(before, after)
		if err != nil {
			return err
		}
		for index := range changes {
			if m.set.Hides(changes[index].Field) {
				changes[index] = change.Redacted(changes[index].Field)
			}
		}
		return m.finish(ctx, tx, values, append(changes, written...))
	})
}

func valuesOf(after any) (record.Values, error) {
	changes, err := change.Between(nil, after)
	values := record.Values{}
	for _, one := range changes {
		values[one.Field] = one.New
	}
	return values, err
}

func (m *merging) customField(key string) *fields.Resolved {
	if known := m.set.Active(key); known != nil && known.Custom() && known.Access == fields.Editable {
		return known
	}
	return nil
}

func (m *merging) plan(ctx context.Context, db *database.DB, sides map[string]string) error {
	keys, err := m.mergeKeys(ctx)
	if err != nil {
		return err
	}
	all, err := fields.All(ctx, m.Entity)
	if err != nil {
		return err
	}
	stored, err := all.Values(ctx, db, []string{m.primary, m.duplicate})
	if err != nil {
		return err
	}
	var problems fault.Problems
	m.choices = map[string]bool{}
	for _, key := range slices.Sorted(maps.Keys(sides)) {
		side := strings.TrimSpace(sides[key])
		switch {
		case side != "primary" && side != "duplicate":
			problems.Check("fields."+key, "must be primary or duplicate")
		case m.customField(key) == nil && (!slices.Contains(keys, key) || !choosable(m.set, key)):
			problems.Check("fields."+key, "is not a mergeable field")
		default:
			m.choices[key] = side == "duplicate"
		}
	}
	if err := problems.Failure("invalid merge"); err != nil {
		return err
	}
	m.updates, m.protected = record.Values{}, record.Values{}
	mine, theirs := stored[m.primary], stored[m.duplicate]
	for _, known := range all.CustomFields() {
		key := known.Definition.Key
		if !known.Definition.Active || known.Definition.IsFormula() {
			continue
		}
		empty, other := field.Empty(mine[key]), field.Empty(theirs[key])
		chosen, made := m.choices[key]
		switch {
		case m.customField(key) == nil:
			if empty && !other {
				m.protected[key] = theirs[key]
			}
		case (chosen || !made && empty) && (made || !other) && !equal(mine[key], theirs[key]):
			m.updates[key] = theirs[key]
		}
	}
	return nil
}

func equal(left, right any) bool {
	changes, err := change.Between(map[string]any{"value": left}, map[string]any{"value": right})
	return err == nil && len(changes) == 0
}

type copied struct {
	primary, duplicate, merged record.Values
	columns                    []string
}

func (m *merging) load(ctx context.Context) (*copied, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	for _, needed := range []struct {
		id         string
		permission access.Permission
	}{{m.primary, m.Update}, {m.duplicate, m.Delete}} {
		if reached, err := records.Reachable(ctx, db, m.Entity, m.Read, needed.id, ""); err != nil {
			return nil, err
		} else if !reached {
			return nil, m.missing()
		}
		scope, visible, err := seen(ctx, needed.permission)
		if err != nil {
			return nil, err
		}
		if visible.Reach == access.Organization {
			continue
		}
		if reached, err := records.Reachable(access.With(ctx, scope), db, m.Entity, needed.permission, needed.id, ""); err != nil {
			return nil, err
		} else if !reached {
			return nil, fault.New(fault.Forbidden, access.CodePermissionDenied, "you are not allowed to change this record")
		}
	}
	var keys []string
	for _, known := range m.mergeable() {
		keys = append(keys, known.Key)
	}
	found, err := records.Columns(ctx, m.Entity, []string{m.primary, m.duplicate}, keys...)
	if err != nil {
		return nil, err
	}
	pair := &copied{primary: found[m.primary], duplicate: found[m.duplicate]}
	if pair.primary == nil || pair.duplicate == nil {
		return nil, m.missing()
	}
	m.name, _ = pair.duplicate[m.Title].(string)
	return pair, nil
}

func (c *copied) choose(m *merging) {
	c.merged = maps.Clone(c.primary)
	for _, known := range m.mergeable() {
		mine, theirs := c.primary[known.Key], c.duplicate[known.Key]
		if !merges.UseDuplicate(m.choices, known.Key, field.Empty(mine), field.Empty(theirs)) || equal(mine, theirs) || known.Key == m.Title && field.Empty(theirs) {
			continue
		}
		c.merged[known.Key] = theirs
		c.columns = append(c.columns, known.StoredIn())
	}
}

func (m *merging) lock(ctx context.Context, tx *database.Tx) error {
	current, err := m.versions(ctx, tx, []string{m.primary, m.duplicate}, " FOR UPDATE")
	if err != nil {
		return err
	}
	for _, id := range []string{m.primary, m.duplicate} {
		before, known := m.read[id]
		now, still := current[id]
		if !known || !still {
			return m.missing()
		}
		if before != nil && now != nil {
			if err := crud.CheckVersion(&before.Time, now.Time); err != nil {
				return err
			}
		}
	}
	if now := current[m.primary]; now != nil {
		if err := crud.CheckVersion(m.expected, now.Time); err != nil {
			return err
		}
	}
	if m.family == generic {
		return nil
	}
	found, err := module.Extensions[leads.MergeHistory](ctx)
	if err != nil || len(found) != 1 {
		return err
	}
	m.history = found[0]
	m.stage, m.staged, err = m.history.Stage(ctx, tx, m.Type, m.primary)
	return err
}

func (m *merging) retire(ctx context.Context, tx *database.Tx) (err error) {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	if m.moved, err = moveCore(ctx, tx, m.Type, m.duplicate, m.primary); err != nil {
		return err
	}
	owners, err := module.Extensions[merges.References](ctx)
	if err != nil {
		return err
	}
	for _, owner := range owners {
		moved, err := owner.Move(ctx, tx, m.Type, m.duplicate, m.primary)
		if err != nil {
			return err
		}
		for key, count := range moved {
			m.moved[key] += count
		}
	}
	if err := recordMerge(ctx, tx, m.Type, m.duplicate, m.primary, scope.UserID, m.at); err != nil {
		return err
	}
	if err := resolveMerged(ctx, tx, m.Type, m.duplicate, m.primary, scope.UserID, m.at); err != nil {
		return err
	}
	subject := m.Ref(m.duplicate)
	before, err := records.Locked(ctx, tx, m.Entity, m.duplicate)
	if err != nil {
		return err
	}
	if err := records.Deleting(ctx, tx, m.Entity, subject, before); err != nil {
		return err
	}
	if m.owner != nil {
		err = m.owner.Retire(ctx, tx, m.duplicate, m.at)
	} else {
		err = records.Retire(ctx, tx, m.Entity, m.duplicate, m.at)
	}
	if err != nil {
		return err
	}
	return records.Deleted(ctx, tx, m.Entity, subject)
}

func (m *merging) storeCustom(ctx context.Context, tx *database.Tx, values record.Values) ([]change.Field, error) {
	var changes []change.Field
	for _, part := range []struct {
		values    record.Values
		protected bool
	}{{m.updates, false}, {m.protected, true}} {
		if len(part.values) == 0 {
			continue
		}
		within := ctx
		if part.protected {
			within = access.With(ctx, access.System())
		}
		all, err := fields.All(within, m.Entity)
		if err != nil {
			return nil, err
		}
		current, err := all.Values(within, tx, []string{m.primary})
		if err != nil {
			return nil, err
		}
		prepared, err := fields.Prepare(within, tx, &fields.Input{
			Entity: m.Entity, Record: m.Ref(m.primary), Mode: record.Updating, Values: part.values, Current: current[m.primary], System: values,
		})
		if err != nil {
			return nil, err
		}
		if err := prepared.Failure(); err != nil {
			return nil, err
		}
		if err := prepared.Store(within, tx); err != nil {
			return nil, err
		}
		for _, one := range prepared.Changes() {
			if part.protected {
				one = change.Redacted(one.Field)
			}
			changes = append(changes, one)
		}
	}
	return changes, nil
}

func (m *merging) finish(ctx context.Context, tx *database.Tx, values record.Values, changes []change.Field) error {
	survivor, duplicate := m.Ref(m.primary), m.Ref(m.duplicate)
	write := &record.Write{Entity: m.Entity, Record: survivor, Mode: record.Updating, Changes: changes, Values: values}
	if len(changes) > 0 {
		if err := records.Validate(ctx, tx, write, nil); err != nil {
			return err
		}
		if err := records.Saved(ctx, tx, write); err != nil {
			return err
		}
	}
	if m.staged && write.Changed(leads.LifecycleStageField) == nil {
		after, found, err := m.history.Stage(ctx, tx, m.Type, m.primary)
		if err != nil {
			return err
		}
		if found {
			if err := m.history.Changed(ctx, tx, survivor, m.stage, after); err != nil {
				return err
			}
		}
	}
	if len(changes) > 0 {
		if err := change.Record(ctx, tx, change.Mutation{Record: &survivor, Type: m.Type + ".updated", Payload: records.ChangesPayload(changes), Changes: changes}); err != nil {
			return err
		}
	}
	if err := change.Record(ctx, tx, change.Mutation{
		Record: &duplicate, Type: m.Type + ".deleted", Payload: map[string]any{"name": m.name, "merged_into": m.primary},
		Changes: []change.Field{{Field: "merged_into", New: m.primary}},
	}); err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &survivor, Type: m.Type + ".merged",
		Payload: map[string]any{
			"survivor_id": m.primary, "merged_id": m.duplicate, "merged_name": m.name, "moved": m.moved,
			"changes": append([]change.Field{}, changes...),
		},
		Changes: append(slices.Clone(changes), change.Field{Field: "merged_id", New: m.duplicate}),
	})
}
