package telephony

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
)

const (
	outcomeKind        = "telephony.call_outcome"
	codeKeyTaken       = "call_outcome_key_taken"
	codeLastActive     = "last_active_call_outcome"
	codeOutcomeMissing = "call_outcome_not_found"
	mostOutcomes       = 50
	longestOutcome     = 140
	refusedOutcome     = "invalid call outcome"
)

type outcome struct {
	ID        string       `db:"id,key" json:"id"`
	Key       string       `db:"key,audit,fixed" json:"key"`
	Name      string       `db:"name,audit" json:"name"`
	Connected bool         `db:"is_connected,audit" json:"is_connected"`
	System    bool         `db:"is_system,fixed" json:"is_system"`
	Active    bool         `db:"is_active,audit" json:"is_active"`
	Position  int          `db:"position,fixed" json:"position"`
	CreatedAt clock.Moment `db:"created_at" json:"created_at"`
	UpdatedAt clock.Moment `db:"updated_at" json:"updated_at"`
}

var outcomeResource = &crud.Resource[outcome]{
	Table: outcomes, Type: outcomeKind, Event: "call_outcome",
	Payload: func(one *outcome) any {
		return map[string]any{"key": one.Key, "name": one.Name, "is_connected": one.Connected, "is_active": one.Active}
	},
}

type createOutcomeRequest struct {
	_         payload.Strict
	Key       *string `json:"key"`
	Name      string  `json:"name"`
	Connected bool    `json:"is_connected,default"`
}

type updateOutcomeRequest struct {
	_         payload.Strict
	Name      *string `json:"name"`
	Connected *bool   `json:"is_connected"`
	Active    *bool   `json:"is_active"`
}

type orderRequest struct {
	_   payload.Strict
	IDs []string `json:"ids"`
}

func outcomeName(written string, problems *fault.Problems) string {
	name := tidied(&written, "name", longestOutcome, problems)
	if name != nil {
		return *name
	}
	if !problems.On("name") {
		problems.Check("name", "is required")
	}
	return ""
}

func resolveOutcome(ctx context.Context, written string, duration *int64, infer bool, problems *fault.Problems) (*outcome, error) {
	if wanted := strings.TrimSpace(written); wanted != "" {
		found, err := outcomeByKey(ctx, wanted)
		if err != nil || found != nil && found.Active {
			return found, err
		}
		problems.Check(outcomeField, "call outcome was not found or is inactive")
		return nil, nil
	}
	if !infer {
		problems.Check(outcomeField, "is required")
		return nil, nil
	}
	known, err := findOutcomes(ctx, false)
	if err != nil {
		return nil, err
	}
	connected := duration != nil && *duration > 0
	place := slices.IndexFunc(known, func(one outcome) bool { return one.Connected == connected })
	if place < 0 {
		problems.Check(outcomeField, "no active call outcome matches the call")
		return nil, nil
	}
	return &known[place], nil
}

func listOutcomes(ctx context.Context, withInactive bool) ([]outcome, error) {
	if access.Require(ctx, access.SettingsManage) != nil {
		if err := access.Require(ctx, crm.ReadTasks); err != nil {
			return nil, err
		}
	}
	return findOutcomes(ctx, withInactive)
}

func freeKey(base string, known []outcome) string {
	taken := func(key string) bool {
		return slices.ContainsFunc(known, func(one outcome) bool { return one.Key == key })
	}
	key := base
	for suffix := 2; taken(key); suffix++ {
		key = base + "_" + strconv.Itoa(suffix)
	}
	return key
}

func createOutcome(ctx context.Context, request createOutcomeRequest) (*outcome, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	var problems fault.Problems
	created := &outcome{ID: clock.NewID(), Name: outcomeName(request.Name, &problems), Connected: request.Connected, Active: true}
	if request.Key != nil {
		if created.Key = strings.TrimSpace(*request.Key); created.Key != "" && !configuration.ValidKey(created.Key) {
			problems.Check("key", "must start with a lowercase letter and use only lowercase letters, digits and underscores")
		}
	}
	known, err := findOutcomes(ctx, true)
	if err != nil {
		return nil, err
	}
	if len(known) >= mostOutcomes {
		problems = append(problems, fault.Violation{Field: "name", Message: "an organization can have at most " + strconv.Itoa(mostOutcomes) + " call outcomes"})
	}
	if err := problems.Failure(refusedOutcome); err != nil {
		return nil, err
	}
	for index := range known {
		if known[index].Key == created.Key {
			return nil, fault.New(fault.Conflict, codeKeyTaken, "another call outcome already uses this key")
		}
		created.Position = max(created.Position, known[index].Position+1)
	}
	if created.Key == "" {
		created.Key = freeKey(configuration.KeyFromName(created.Name), known)
	}
	return created, outcomeResource.Create(ctx, created)
}

func updateOutcome(ctx context.Context, written string, request updateOutcomeRequest, expected *time.Time) (*outcome, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	var current *outcome
	id, valid := clock.ParseID(written)
	if valid {
		var err error
		if current, err = outcomeByID(ctx, id); err != nil {
			return nil, err
		}
	}
	if current == nil {
		return nil, fault.New(fault.NotFound, codeOutcomeMissing, "call outcome was not found")
	}
	if err := outcomeResource.CheckVersion(expected, current); err != nil {
		return nil, err
	}
	var problems fault.Problems
	updated := *current
	if request.Name != nil {
		updated.Name = outcomeName(*request.Name, &problems)
	}
	if request.Connected != nil {
		updated.Connected = *request.Connected
	}
	if request.Active != nil {
		updated.Active = *request.Active
	}
	if err := problems.Failure(refusedOutcome); err != nil {
		return nil, err
	}
	if current.Active && !updated.Active {
		active, err := findOutcomes(ctx, false)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(active, func(one outcome) bool { return one.ID != id }) {
			return nil, fault.New(fault.Conflict, codeLastActive, "the organization needs at least one active call outcome")
		}
	}
	if len(outcomes.Changes(current, &updated)) == 0 {
		return current, nil
	}
	return &updated, outcomeResource.Update(ctx, current, &updated)
}

func reorderOutcomes(ctx context.Context, written []string) ([]outcome, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	known, err := findOutcomes(ctx, true)
	if err != nil {
		return nil, err
	}
	keys := make(map[string]string, len(known))
	var previous, next, ids []string
	for index := range known {
		keys[known[index].ID] = known[index].Key
		previous = append(previous, known[index].Key)
	}
	for _, text := range written {
		id, _ := clock.ParseID(text)
		if outcomeKey, listed := keys[id]; listed {
			ids, next = append(ids, id), append(next, outcomeKey)
			delete(keys, id)
		}
	}
	if len(keys) > 0 || len(ids) != len(written) {
		return nil, fault.Field("invalid order", "ids", "must list every call outcome of the organization exactly once")
	}
	if slices.Equal(previous, next) {
		return known, nil
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveOrder(ctx, tx, ids, clock.Now()); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Type: "call_outcome.reordered", Payload: map[string]any{"keys": next}, Changes: []change.Field{{Field: "order", Old: previous, New: next}},
		})
	})
	if err != nil {
		return nil, err
	}
	return findOutcomes(ctx, true)
}
