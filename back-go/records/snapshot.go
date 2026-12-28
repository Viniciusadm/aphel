package records

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/payload"
	"aphel/record"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

const (
	versionField = "updated_at"
	locking      = " FOR UPDATE"
)

type cell struct {
	kind    field.Type
	precise bool
	value   any
}

func (c *cell) Scan(source any) error {
	if source == nil {
		c.value = nil
		return nil
	}
	switch c.kind {
	case field.Number, field.Currency:
		return c.number(source)
	case field.Checkbox:
		return c.flag(source)
	case field.Date, field.DateTime:
		return c.moment(source)
	case field.MultiSelect, field.References:
		content, _ := source.([]byte)
		return payload.Decode(content, &c.value)
	}
	c.value = text(source)
	return nil
}

func text(source any) string {
	if content, ok := source.([]byte); ok {
		return string(content)
	}
	return fmt.Sprint(source)
}

func (c *cell) number(source any) error {
	content, written := source.([]byte)
	if !written {
		c.value = source
		if small, ok := source.(float32); ok {
			c.value = float64(small)
		}
		return nil
	}
	number, err := decimal.NewFromString(string(content))
	c.value = number.InexactFloat64()
	return err
}

func (c *cell) flag(source any) error {
	number, ok := source.(int64)
	if !ok {
		return fmt.Errorf("unexpected checkbox value %v", source)
	}
	c.value = number != 0
	return nil
}

func (c *cell) moment(source any) error {
	moment, ok := source.(time.Time)
	if !ok {
		return fmt.Errorf("unexpected date value %v", source)
	}
	switch {
	case c.kind == field.Date:
		c.value = moment.Format(field.DayLayout)
	case c.precise:
		c.value = moment.UTC().Format("2006-01-02T15:04:05.000000Z")
	default:
		c.value = moment.UTC().Format("2006-01-02T15:04:05Z")
	}
	return nil
}

func selected(entity *record.Entity, wanted func(*record.Field) bool) []*record.Field {
	var found []*record.Field
	for index := range entity.Fields {
		if known := &entity.Fields[index]; !known.Unavailable && wanted(known) {
			found = append(found, known)
		}
	}
	return found
}

func systemValues(ctx context.Context, q database.Querier, entity *record.Entity, ids []string, wanted func(*record.Field) bool, lock string) (map[string]record.Values, error) {
	return completeValues(ctx, q, entity, ids, wanted, lock, nil)
}

func completeValues(ctx context.Context, q database.Querier, entity *record.Entity, ids []string, wanted func(*record.Field) bool, lock string, beside *reading) (map[string]record.Values, error) {
	known := selected(entity, wanted)
	found := make(map[string]record.Values, len(ids))
	if len(ids) == 0 {
		return found, nil
	}
	query := database.NewStatement("SELECT r.id")
	for _, system := range known {
		query.Add(", " + system.Expression("r"))
	}
	if beside != nil {
		query.Add(", " + beside.Columns)
	}
	query.Add(" FROM " + database.Quote(entity.Table) + " r WHERE r.id IN ").AddList(ids)
	entity.Parted(query, "r")
	_, err := database.Select(ctx, q, func(row database.Row) (id string, err error) {
		cells := make([]cell, len(known))
		targets := make([]any, 0, len(known)+1)
		targets = append(targets, &id)
		for index, system := range known {
			cells[index] = cell{kind: system.Type, precise: system.Key == versionField}
			targets = append(targets, &cells[index])
		}
		if beside != nil {
			value, more := beside.New()
			targets = append(targets, more...)
			defer func() { beside.found[id] = value }()
		}
		if err := row.Scan(targets...); err != nil {
			return id, err
		}
		values := make(record.Values, len(known))
		for index, system := range known {
			values[system.Key] = cells[index].value
		}
		found[id] = values
		return id, nil
	}, query.Add(lock))
	return found, err
}

func every(*record.Field) bool { return true }

func capture(ctx context.Context, q database.Querier, entity *record.Entity, id, lock string) (*record.Snapshot, error) {
	return captureBeside(ctx, q, entity, id, lock, besideOf(entity))
}

func captureBeside(ctx context.Context, q database.Querier, entity *record.Entity, id, lock string, beside *reading) (*record.Snapshot, error) {
	system, err := completeValues(ctx, q, entity, []string{id}, every, lock, beside)
	if err != nil || system[id] == nil {
		return nil, err
	}
	set, err := fields.All(ctx, entity)
	if err != nil {
		return nil, err
	}
	custom, err := set.Values(ctx, q, []string{id})
	if err != nil {
		return nil, err
	}
	snapshot := &record.Snapshot{Record: entity.Ref(id), Values: system[id], Custom: custom[id]}
	if beside != nil {
		snapshot.Beside = beside.found[id]
	}
	return snapshot, nil
}

type Beside struct {
	Columns string
	New     func() (value any, targets []any)
}

type reading struct {
	*Beside
	found map[string]any
}

func besideOf(entity *record.Entity) *reading {
	known, ok := entity.Handler.(*Kind)
	if !ok || known.Beside == nil {
		return nil
	}
	return &reading{known.Beside, map[string]any{}}
}

func Locked(ctx context.Context, tx *database.Tx, entity *record.Entity, id string) (*record.Snapshot, error) {
	return capture(ctx, tx, entity, id, locking)
}

func Read(ctx context.Context, entity *record.Entity, id string) (*record.Snapshot, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return capture(ctx, db, entity, id, "")
}

func Contributed(ctx context.Context, q database.Querier, entity *record.Entity, ids []string) (map[string]record.Values, error) {
	added := func(known *record.Field) bool { return known.Contributed() }
	if len(selected(entity, added)) == 0 {
		return map[string]record.Values{}, nil
	}
	return systemValues(ctx, q, entity, ids, added, "")
}

type State struct {
	OperationID     string           `json:"operation_id"`
	RecordType      string           `json:"record_type"`
	RecordID        string           `json:"record_id"`
	Phase           string           `json:"phase"`
	Before          *record.Snapshot `json:"before"`
	BeforeAvailable bool             `json:"before_available"`
	Proposed        *record.Snapshot `json:"proposed"`
	Persisted       *record.Snapshot `json:"persisted"`
}

type operation struct {
	id      string
	states  map[change.Ref]*State
	removed map[change.Ref]bool
}

type operationKey struct{}

func operationOf(tx *database.Tx) *operation {
	return database.Attached(tx, operationKey{}, func() *operation {
		return &operation{id: clock.NewID(), states: map[change.Ref]*State{}, removed: map[change.Ref]bool{}}
	})
}

func StateOf(tx *database.Tx, subject change.Ref) *State { return operationOf(tx).states[subject] }

func begin(tx *database.Tx, subject change.Ref, phase string, before *record.Snapshot) *State {
	known := operationOf(tx)
	state := &State{OperationID: known.id, RecordType: subject.Type, RecordID: subject.ID, Phase: phase, Before: before, BeforeAvailable: true}
	known.states[subject] = state
	return state
}

func Described(tx *database.Tx, subject change.Ref) State {
	if known := StateOf(tx, subject); known != nil {
		return *known
	}
	return State{OperationID: operationOf(tx).id, RecordType: subject.Type, RecordID: subject.ID}
}

func Resume(tx *database.Tx, state *State) {
	known := operationOf(tx)
	known.id = state.OperationID
	known.states[change.Ref{Type: state.RecordType, ID: state.RecordID}] = state
}

func (s *State) JSON() (json.RawMessage, error) { return payload.Encode(s) }
