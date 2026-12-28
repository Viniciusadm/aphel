package pricing

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	lines "aphel/contracts/line_items"
	"aphel/database"
	"aphel/fault"

	"github.com/shopspring/decimal"
)

const (
	eventLimits    = "discount_limits.updated"
	percentProblem = "must be a number between 0 and 100 with at most 2 decimal places"
	repeated       = "is declared more than once"
)

var hundred = decimal.NewFromInt(100)

type Limit struct {
	RoleID   string  `json:"role_id"`
	RoleKey  string  `json:"role_key"`
	RoleName string  `json:"role_name"`
	Percent  *string `json:"max_discount_percent"`
}

type limitRequest struct {
	RoleID  string `json:"role_id"`
	Percent any    `json:"max_discount_percent,default"`
}

type limitsRequest struct {
	Limits []limitRequest `json:"limits"`
}

func percentOf(written string) (string, bool) {
	value, err := decimal.NewFromString(strings.TrimSpace(written))
	if err != nil || value.IsNegative() || value.GreaterThan(hundred) || !value.Equal(value.Truncate(2)) {
		return "", false
	}
	return value.String(), true
}

func limits(ctx context.Context) ([]Limit, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	return storedLimits(ctx)
}

func wantedLimits(current []Limit, requests []limitRequest) (map[string]*string, error) {
	var problems fault.Problems
	wanted := map[string]*string{}
	for index, request := range requests {
		at := func(key string) string { return fmt.Sprintf("limits.%d.%s", index, key) }
		id, valid := clock.ParseID(strings.TrimSpace(request.RoleID))
		if !valid || !slices.ContainsFunc(current, func(known Limit) bool { return known.RoleID == id }) {
			problems.Check(at("role_id"), "is not a role of the organization")
			continue
		}
		if _, declared := wanted[id]; declared {
			problems.Check(at("role_id"), repeated)
			continue
		}
		written := lines.InputText(request.Percent)
		if written == "" {
			wanted[id] = nil
			continue
		}
		percent, valid := percentOf(written)
		if !valid {
			problems.Check(at("max_discount_percent"), percentProblem)
			continue
		}
		wanted[id] = &percent
	}
	return wanted, problems.Failure("invalid discount limits")
}

func same(left, right *string) bool {
	return left == right || left != nil && right != nil && *left == *right
}

func setLimits(ctx context.Context, request *limitsRequest) ([]Limit, error) {
	current, err := limits(ctx)
	if err != nil {
		return nil, err
	}
	wanted, err := wantedLimits(current, request.Limits)
	if err != nil {
		return nil, err
	}
	var changes []change.Field
	var updated []Limit
	announced := []map[string]any{}
	for index := range current {
		known := &current[index]
		next := wanted[known.RoleID]
		if same(known.Percent, next) {
			continue
		}
		changes = append(changes, change.Field{Field: known.RoleKey, Old: known.Percent, New: next})
		announced = append(announced, map[string]any{"role": known.RoleKey, "old": known.Percent, "new": next})
		known.Percent = next
		updated = append(updated, *known)
	}
	if len(updated) == 0 {
		return current, nil
	}
	return current, inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		now := clock.Now()
		for index := range updated {
			if err := saveLimit(ctx, tx, &updated[index], now); err != nil {
				return err
			}
		}
		return change.Record(ctx, tx, change.Mutation{Type: eventLimits, Payload: map[string]any{"changes": announced}, Changes: changes})
	})
}
