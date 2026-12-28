package guest

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/records"
	"aphel/tenant"
)

const (
	codeBatchInvalid = "plugin_batch_invalid"
	mostMutations    = 100
	largestBatch     = 1 << 20
	reference        = "$ref"
)

func (c *call) applyRecords(ctx context.Context, mutations []Mutation) ([]string, error) {
	if c.retryable {
		for index := range mutations {
			if err := c.repeatableMutation(&mutations[index]); err != nil {
				return nil, err
			}
		}
	}
	return apply(c.reasoned(ctx), mutations)
}

func (c *call) repeatableMutation(mutation *Mutation) error {
	switch {
	case mutation.ID != nil && mutation.Expected != nil:
		return nil
	case mutation.ID == nil && mutation.Expected == nil:
		return c.repeatable(mutation.RecordType, mutation.Values)
	}
	return effectRequired()
}

func apply(ctx context.Context, mutations []Mutation) ([]string, error) {
	if len(mutations) == 0 || len(mutations) > mostMutations {
		return nil, fault.Newf(fault.Validation, codeBatchInvalid, "a batch has 1 to %d mutations", mostMutations)
	}
	size := 0
	for _, mutation := range mutations {
		size += len(mutation.Values)
	}
	if size > largestBatch {
		return nil, fault.Newf(fault.Validation, codeBatchInvalid, "the values of a batch exceed %d bytes", largestBatch)
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(mutations))
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for index := range mutations {
			id, err := mutations[index].apply(ctx, tx, ids)
			if err != nil {
				return at(index, err)
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	applied := make([]string, len(ids))
	for index, id := range ids {
		if applied[index], err = existing(ctx, mutations[index].RecordType, id); err != nil {
			return nil, err
		}
	}
	return applied, nil
}

func (m *Mutation) apply(ctx context.Context, tx *database.Tx, ids []string) (string, error) {
	entity, err := entityOf(ctx, m.RecordType)
	if err != nil {
		return "", err
	}
	parsed, err := parse(m.Values)
	if err != nil {
		return "", err
	}
	if parsed, err = resolved(parsed, ids); err != nil {
		return "", err
	}
	content, err := payload.Encode(parsed)
	if err != nil {
		return "", err
	}
	if m.ID == nil && m.Expected != nil {
		return "", invalid("expected-updated-at only applies to updates")
	}
	written, err := records.ReadBody(entity, json.RawMessage(content))
	if err != nil {
		return "", err
	}
	if m.ID == nil {
		created, err := records.CreateIn(ctx, tx, entity, written)
		if err != nil {
			return "", err
		}
		return created.Record.ID, nil
	}
	id, err := recordID(*m.ID)
	if err != nil {
		return "", err
	}
	if m.Expected != nil {
		if written.Expected, err = version(*m.Expected); err != nil {
			return "", err
		}
	}
	_, err = records.ChangeIn(ctx, tx, entity, id, written)
	return id, err
}

func resolved(value any, ids []string) (any, error) {
	switch value := value.(type) {
	case map[string]any:
		if written, found := value[reference]; found && len(value) == 1 {
			return earlier(written, ids)
		}
		for key, nested := range value {
			known, err := resolved(nested, ids)
			if err != nil {
				return nil, err
			}
			value[key] = known
		}
	case []any:
		for index, nested := range value {
			known, err := resolved(nested, ids)
			if err != nil {
				return nil, err
			}
			value[index] = known
		}
	}
	return value, nil
}

func earlier(written any, ids []string) (string, error) {
	content, err := json.Marshal(written)
	var index uint64
	if err != nil || json.Unmarshal(content, &index) != nil {
		return "", invalid("$ref must be the index of an earlier mutation")
	}
	if index > math.MaxInt || int(index) >= len(ids) {
		return "", invalid("$ref %d does not point to an earlier mutation", index)
	}
	return ids[index], nil
}

func at(index int, err error) error {
	known := *fault.From(err)
	if known.Kind == fault.Internal || known.Kind == fault.Persistence || known.Kind == fault.Configuration {
		return err
	}
	prefix := fmt.Sprintf("mutations[%d]", index)
	known.Message = prefix + ": " + known.Message
	if len(known.Fields) > 0 {
		if known.Code == "" {
			known.Code = codeBatchInvalid
		}
		problems := make([]fault.Violation, len(known.Fields))
		for position, problem := range known.Fields {
			problem.Field = prefix + "." + problem.Field
			problems[position] = problem
		}
		known.Fields = problems
	}
	return &known
}
