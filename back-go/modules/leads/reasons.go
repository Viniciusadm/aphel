package leads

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
	"aphel/contracts/people"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/tenant"
)

const (
	manage = access.Permission("lifecycle.manage")

	reasonKind    = "leads.lead_disqualification_reason"
	reasonEvent   = "lead_disqualification_reason"
	reasonOrder   = reasonEvent + ".reordered"
	mostReasons   = 50
	longestReason = 140
)

type Reason struct {
	ID        string       `json:"id" db:"id,key"`
	Key       string       `json:"key" db:"key,audit,fixed"`
	Name      string       `json:"name" db:"name,audit"`
	Active    bool         `json:"is_active" db:"is_active,audit"`
	Position  int          `json:"position" db:"position,fixed"`
	CreatedAt clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt clock.Moment `json:"updated_at" db:"updated_at"`
}

var reasonResource = &crud.Resource[Reason]{Table: reasons, Type: reasonKind, Event: reasonEvent, Payload: func(reason *Reason) any {
	return map[string]any{"key": reason.Key, "name": reason.Name, "is_active": reason.Active}
}}

func reasonMissing() error {
	return fault.New(fault.NotFound, "disqualification_reason_not_found", "disqualification reason was not found")
}

type createReasonRequest struct {
	_    payload.Strict
	Key  *string `json:"key"`
	Name string  `json:"name"`
}

type updateReasonRequest struct {
	_      payload.Strict
	Name   *string `json:"name"`
	Active *bool   `json:"is_active"`
}

type orderRequest struct {
	_   payload.Strict
	IDs []string `json:"ids"`
}

func reasonName(written string, problems *fault.Problems) string {
	name := strings.TrimSpace(written)
	if name == "" {
		problems.Check("name", "is required")
	} else if utf8.RuneCountInString(name) > longestReason {
		problems.Check("name", fmt.Sprintf("must have at most %d characters", longestReason))
	}
	return name
}

func listReasons(ctx context.Context, inactive bool) ([]Reason, error) {
	if err := access.Require(ctx, people.Read); err != nil {
		return nil, err
	}
	return listedReasons(ctx, inactive)
}

func createReason(ctx context.Context, request *createReasonRequest) (*Reason, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	var problems fault.Problems
	reason := &Reason{ID: clock.NewID(), Name: reasonName(request.Name, &problems), Active: true}
	key := trimmed(request.Key)
	if key != nil && !configuration.ValidKey(*key) {
		problems.Check("key", "must start with a lowercase letter and use only lowercase letters, digits and underscores")
	}
	existing, err := listedReasons(ctx, true)
	if err != nil {
		return nil, err
	}
	if len(existing) >= mostReasons {
		problems.Check("name", fmt.Sprintf("an organization can have at most %d disqualification reasons", mostReasons))
	}
	if err := problems.Failure("invalid disqualification reason"); err != nil {
		return nil, err
	}
	if reason.Key, err = freeKey(existing, key, reason.Name); err != nil {
		return nil, err
	}
	reason.Position = nextPosition(existing)
	return reason, reasonResource.Create(ctx, reason)
}

func freeKey(existing []Reason, wanted *string, name string) (string, error) {
	taken := func(key string) bool {
		return slices.ContainsFunc(existing, func(known Reason) bool { return known.Key == key })
	}
	if wanted != nil {
		if taken(*wanted) {
			return "", fault.New(fault.Conflict, "disqualification_reason_key_taken", "another disqualification reason already uses this key")
		}
		return *wanted, nil
	}
	base := configuration.KeyFromName(name)
	candidate := base
	for suffix := 2; taken(candidate); suffix++ {
		candidate = fmt.Sprintf("%s_%d", base, suffix)
	}
	return candidate, nil
}

func nextPosition(existing []Reason) int {
	next := 0
	for _, known := range existing {
		next = max(next, known.Position+1)
	}
	return next
}

func findReason(ctx context.Context, written string) (*Reason, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, reasonMissing()
	}
	found, err := reasonByID(ctx, id)
	if err == nil && found == nil {
		err = reasonMissing()
	}
	return found, err
}

func managedReason(ctx context.Context, written string) (*Reason, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	return findReason(ctx, written)
}

func updateReason(ctx context.Context, id string, expected *time.Time, request *updateReasonRequest) (*Reason, error) {
	current, err := managedReason(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := reasonResource.CheckVersion(expected, current); err != nil {
		return nil, err
	}
	var problems fault.Problems
	next := *current
	if request.Name != nil {
		next.Name = reasonName(*request.Name, &problems)
	}
	set(&next.Active, request.Active)
	if err := problems.Failure("invalid disqualification reason"); err != nil {
		return nil, err
	}
	if len(reasons.Changes(current, &next)) == 0 {
		return current, nil
	}
	return &next, reasonResource.Update(ctx, current, &next)
}

func deleteReason(ctx context.Context, id string) error {
	current, err := managedReason(ctx, id)
	if err != nil {
		return err
	}
	return reasonResource.Delete(ctx, current)
}

func reorderReasons(ctx context.Context, request *orderRequest) ([]Reason, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	existing, err := listedReasons(ctx, true)
	if err != nil {
		return nil, err
	}
	keys := map[string]string{}
	previous := make([]string, len(existing))
	for index, known := range existing {
		keys[known.ID], previous[index] = known.Key, known.Key
	}
	var ids, ordered []string
	for _, written := range request.IDs {
		id, _ := clock.ParseID(written)
		if key, known := keys[id]; known {
			ids, ordered = append(ids, id), append(ordered, key)
			delete(keys, id)
		}
	}
	if len(ordered) != len(existing) || len(request.IDs) != len(existing) {
		return nil, fault.Field("invalid order", "ids", "must list every disqualification reason of the organization exactly once")
	}
	if slices.Equal(previous, ordered) {
		return existing, nil
	}
	if err := transaction(ctx, func(tx *database.Tx) error {
		if err := placeReasons(ctx, tx, ids, clock.Now()); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Type: reasonOrder, Payload: map[string]any{"keys": ordered}, Changes: []change.Field{{Field: "order", Old: previous, New: ordered}},
		})
	}); err != nil {
		return nil, err
	}
	return listedReasons(ctx, true)
}

func transaction(ctx context.Context, work func(*database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}
