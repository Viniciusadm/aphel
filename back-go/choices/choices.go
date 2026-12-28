package choices

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/table"
	"aphel/tenant"
)

type Choice struct {
	ID        string       `json:"id" db:"id,key"`
	Key       string       `json:"key" db:"key,audit,fixed"`
	Name      string       `json:"name" db:"name,audit"`
	Active    bool         `json:"is_active" db:"is_active,audit"`
	Position  int          `json:"position" db:"position,fixed"`
	CreatedAt clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt clock.Moment `json:"updated_at" db:"updated_at"`
}

type List struct {
	Path, Param string
	Type, Event string
	Code, Label string
	Most        int
	Longest     int
	Read        access.Permission
	Manage      access.Permission
	Reference   string
	Table       *table.Table[Choice]
}

type createRequest struct {
	_    payload.Strict
	Key  *string `json:"key"`
	Name string  `json:"name"`
}

type updateRequest struct {
	_      payload.Strict
	Name   *string `json:"name"`
	Active *bool   `json:"is_active"`
}

type orderRequest struct {
	_   payload.Strict
	IDs []string `json:"ids"`
}

func (l *List) resource() *crud.Resource[Choice] {
	return &crud.Resource[Choice]{Table: l.Table, Type: l.Type, Event: l.Event, Payload: func(choice *Choice) any {
		return map[string]any{"key": choice.Key, "name": choice.Name, "is_active": choice.Active}
	}}
}

func (l *List) missing() error {
	return fault.New(fault.NotFound, l.Code+"_not_found", l.Label+" was not found")
}

func (l *List) name(written string, problems *fault.Problems) string {
	name := strings.TrimSpace(written)
	if name == "" {
		problems.Check("name", "is required")
	} else if utf8.RuneCountInString(name) > l.Longest {
		problems.Check("name", fmt.Sprintf("must have at most %d characters", l.Longest))
	}
	return name
}

func (l *List) list(ctx context.Context, inactive bool) ([]Choice, error) {
	if err := access.Require(ctx, l.Read); err != nil {
		return nil, err
	}
	return l.Listed(ctx, inactive)
}

func (l *List) create(ctx context.Context, request createRequest) (*Choice, error) {
	if err := access.Require(ctx, l.Manage); err != nil {
		return nil, err
	}
	var problems fault.Problems
	choice := &Choice{ID: clock.NewID(), Name: l.name(request.Name, &problems), Active: true}
	key := httpapi.Trimmed(request.Key)
	if key != "" && !configuration.ValidKey(key) {
		problems.Check("key", "must start with a lowercase letter and use only lowercase letters, digits and underscores")
	}
	existing, err := l.Listed(ctx, true)
	if err != nil {
		return nil, err
	}
	if len(existing) >= l.Most {
		problems.Check("name", fmt.Sprintf("an organization can have at most %d %ss", l.Most, l.Label))
	}
	if err := problems.Failure("invalid " + l.Label); err != nil {
		return nil, err
	}
	if choice.Key, err = l.freeKey(existing, key, choice.Name); err != nil {
		return nil, err
	}
	choice.Position = nextPosition(existing)
	return choice, l.resource().Create(ctx, choice)
}

func (l *List) freeKey(existing []Choice, wanted, name string) (string, error) {
	taken := func(key string) bool {
		return slices.ContainsFunc(existing, func(known Choice) bool { return known.Key == key })
	}
	if wanted != "" {
		if taken(wanted) {
			return "", fault.New(fault.Conflict, l.Code+"_key_taken", "another "+l.Label+" already uses this key")
		}
		return wanted, nil
	}
	return configuration.FreeKey(name, len(name)+len("option_"), taken), nil
}

func nextPosition(existing []Choice) int {
	next := 0
	for _, known := range existing {
		next = max(next, known.Position+1)
	}
	return next
}

func (l *List) managed(ctx context.Context, written string) (*Choice, error) {
	if err := access.Require(ctx, l.Manage); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, l.missing()
	}
	found, err := l.ByID(ctx, id)
	if err == nil && found == nil {
		err = l.missing()
	}
	return found, err
}

func (l *List) update(ctx context.Context, id string, expected *time.Time, request updateRequest) (*Choice, error) {
	current, err := l.managed(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := l.resource().CheckVersion(expected, current); err != nil {
		return nil, err
	}
	var problems fault.Problems
	next := *current
	if request.Name != nil {
		next.Name = l.name(*request.Name, &problems)
	}
	if request.Active != nil {
		next.Active = *request.Active
	}
	if err := problems.Failure("invalid " + l.Label); err != nil {
		return nil, err
	}
	if len(l.Table.Changes(current, &next)) == 0 {
		return current, nil
	}
	return &next, l.resource().Update(ctx, current, &next)
}

func (l *List) remove(ctx context.Context, id string) error {
	current, err := l.managed(ctx, id)
	if err != nil {
		return err
	}
	return l.resource().Delete(ctx, current)
}

func (l *List) ordered(existing []Choice, written []string) (ids, keys []string, err error) {
	known := make(map[string]string, len(existing))
	for _, choice := range existing {
		known[choice.ID] = choice.Key
	}
	for _, one := range written {
		id, _ := clock.ParseID(one)
		if key, found := known[id]; found {
			ids, keys = append(ids, id), append(keys, key)
			delete(known, id)
		}
	}
	if len(keys) != len(existing) || len(written) != len(existing) {
		return nil, nil, fault.Field("invalid order", "ids", "must list every "+l.Label+" of the organization exactly once")
	}
	return ids, keys, nil
}

func (l *List) reorder(ctx context.Context, request orderRequest) ([]Choice, error) {
	if err := access.Require(ctx, l.Manage); err != nil {
		return nil, err
	}
	existing, err := l.Listed(ctx, true)
	if err != nil {
		return nil, err
	}
	ids, keys, err := l.ordered(existing, request.IDs)
	if err != nil {
		return nil, err
	}
	previous := make([]string, len(existing))
	for index, choice := range existing {
		previous[index] = choice.Key
	}
	if slices.Equal(previous, keys) {
		return existing, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := l.place(ctx, tx, ids, clock.Now()); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Type: l.Event + ".reordered", Payload: map[string]any{"keys": keys}, Changes: []change.Field{{Field: "order", Old: previous, New: keys}},
		})
	}); err != nil {
		return nil, err
	}
	return l.Listed(ctx, true)
}
