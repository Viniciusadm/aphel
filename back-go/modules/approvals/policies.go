package approvals

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/records"
	"aphel/tenant"
)

func loadPolicy(ctx context.Context, written string) (*policy, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missingPolicy()
	}
	known, err := findPolicy(ctx, id)
	if err == nil && known == nil {
		err = missingPolicy()
	}
	return known, err
}

func listPolicies(ctx context.Context, kind string, active *bool) ([]policy, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	return policiesOf(ctx, kind, active)
}

func (p *policy) record(ctx context.Context, tx *database.Tx, event string, before *policy) error {
	var old any
	if before != nil {
		old = before.summary()
	}
	changes, err := change.Between(old, p.summary())
	if err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{Record: p.ref(), Type: event, Payload: map[string]any{"changes": changes, "policy": p.summary()}, Changes: changes})
}

func transaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func createPolicy(ctx context.Context, sent *sentPolicy) (*policy, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	written := &draft{key: httpapi.Trimmed(sent.Key), condition: always, active: true}
	written.apply(sent)
	added, err := written.build(ctx, nil, clock.Now())
	if err != nil {
		return nil, err
	}
	taken, position, err := place(ctx, added.Key)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, fault.New(fault.Conflict, codeKeyTaken, "another approval policy already uses this key")
	}
	added.Position = position
	return added, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := added.insert(ctx, tx); err != nil {
			return err
		}
		return added.record(ctx, tx, policyCreated, nil)
	})
}

func updatePolicy(ctx context.Context, id string, sent *sentPolicy, expected *time.Time) (*policy, error) {
	current, err := loadPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	if sent.Key != nil && strings.TrimSpace(*sent.Key) != current.Key {
		return nil, fault.Field(invalidPolicy, "key", "cannot be changed")
	}
	written := current.draft()
	written.apply(sent)
	wanted, err := written.build(ctx, current, clock.Now())
	if err != nil {
		return nil, err
	}
	changes, err := change.Between(current.summary(), wanted.summary())
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return current, nil
	}
	return wanted, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := cancelOf(ctx, tx, current.ID, policyChangedReason); err != nil {
			return err
		}
		if err := wanted.update(ctx, tx); err != nil {
			return err
		}
		return wanted.record(ctx, tx, policyUpdated, current)
	})
}

func deletePolicy(ctx context.Context, id string, expected *time.Time) error {
	current, err := loadPolicy(ctx, id)
	if err != nil {
		return err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return err
	}
	changes, err := change.Between(current.summary(), nil)
	if err != nil {
		return err
	}
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := cancelOf(ctx, tx, current.ID, policyDeletedReason); err != nil {
			return err
		}
		if err := policies.Delete(ctx, tx, current); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Record: current.ref(), Type: policyDeleted, Payload: map[string]any{"key": current.Key, "name": current.Name}, Changes: changes})
	})
}

func reorder(ctx context.Context, ids []string) ([]policy, error) {
	known, err := listPolicies(ctx, "", nil)
	if err != nil {
		return nil, err
	}
	var ordered []policy
	holds := func(among []policy, id string) int {
		return slices.IndexFunc(among, func(one policy) bool { return one.ID == id })
	}
	for index, written := range ids {
		id, _ := clock.ParseID(strings.TrimSpace(written))
		position := holds(known, id)
		if position < 0 || holds(ordered, id) >= 0 {
			return nil, fault.Field(invalidPolicy, fmt.Sprintf("ids.%d", index), "must be a distinct approval policy id")
		}
		ordered = append(ordered, known[position])
	}
	for _, one := range known {
		if holds(ordered, one.ID) < 0 {
			ordered = append(ordered, one)
		}
	}
	before, after := keysOf(known), keysOf(ordered)
	if slices.Equal(before, after) {
		return known, nil
	}
	now := clock.Moment{Time: clock.Now()}
	for index := range ordered {
		if ordered[index].Position != index {
			ordered[index].Position, ordered[index].UpdatedAt = index, now
		}
	}
	changes := []change.Field{{Field: "order", Old: before, New: after}}
	return ordered, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := setPositions(ctx, tx, ordered, now.Time); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Record: &change.Ref{Type: policyType, ID: noRecord}, Type: policiesReordered, Payload: records.ChangesPayload(changes), Changes: changes})
	})
}

func keysOf(known []policy) []string {
	keys := make([]string, len(known))
	for index := range known {
		keys[index] = known[index].Key
	}
	return keys
}
