package assignment

import (
	"context"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
)

type entryQuery struct {
	RuleID     *string `query:"rule_id"`
	UserID     *string `query:"user_id"`
	RecordType *string `query:"record_type"`
	Source     *source `query:"source"`
}

func entries(ctx context.Context, wanted *entryQuery, page httpapi.Page) ([]entry, int, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, 0, err
	}
	var problems fault.Problems
	for _, filter := range []struct {
		value   **string
		name    string
		message string
	}{{&wanted.RuleID, "rule_id", "must be a valid rule id"}, {&wanted.UserID, "user_id", "must be a valid user id"}} {
		written := trimmed(*filter.value)
		*filter.value = written
		if written == nil {
			continue
		}
		id, valid := clock.ParseID(*written)
		if !valid {
			problems.Check(filter.name, filter.message)
		}
		*filter.value = &id
	}
	wanted.RecordType = trimmed(wanted.RecordType)
	if err := problems.Failure("invalid assignment filter"); err != nil {
		return nil, 0, err
	}
	return pageOfEntries(ctx, wanted, page)
}
