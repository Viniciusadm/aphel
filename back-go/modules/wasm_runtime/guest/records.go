package guest

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	usualPage    = 25
	largestPage  = 100
	cursorPrefix = "o:"
)

func parse(written string) (any, error) {
	var value any
	if payload.Decode([]byte(written), &value) != nil {
		return nil, invalid("the plugin sent invalid JSON")
	}
	return value, nil
}

func encoded(value any) (string, error) {
	written, err := payload.Encode(value)
	return string(written), err
}

func recordID(written string) (string, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return "", invalid("the record id is invalid")
	}
	return id, nil
}

func entityOf(ctx context.Context, kind string) (*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return registry.Require(kind)
}

func readable(ctx context.Context, kind string) (*record.Entity, error) {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	return entity, access.Require(ctx, entity.Read)
}

func loaded(ctx context.Context, kind, written string) (record.Values, error) {
	entity, err := readable(ctx, kind)
	if err != nil {
		return nil, err
	}
	id, err := recordID(written)
	if err != nil {
		return nil, err
	}
	return records.Load(ctx, entity, id)
}

func recordNotFound() error {
	return fault.New(fault.NotFound, codeRecordNotFound, "the record does not exist or the plugin cannot read it")
}

func existing(ctx context.Context, kind, id string) (string, error) {
	found, err := loaded(ctx, kind, id)
	if err != nil {
		return "", err
	}
	if found == nil {
		return "", recordNotFound()
	}
	return encoded(found)
}

func (c *call) getRecord(ctx context.Context, kind, id string) (*string, error) {
	found, err := loaded(ctx, kind, id)
	if err != nil || found == nil {
		return nil, err
	}
	written, err := encoded(found)
	return &written, err
}

func numbered(written *uint32, usual uint32) int {
	if written == nil {
		return int(usual)
	}
	return max(int(*written), 1)
}

func (q *ListQuery) build(offset, limit int) (*query.Query, error) {
	wanted := &query.Query{Offset: offset, Limit: limit}
	if q.Filter != nil {
		if !json.Valid([]byte(*q.Filter)) {
			return nil, invalid("the plugin sent invalid JSON")
		}
		filter, err := query.ReadFilter([]byte(*q.Filter))
		if err != nil {
			return nil, invalid("the filter must be a filter group or condition")
		}
		wanted.Filter = filter
	}
	if q.Sort != nil {
		wanted.Sort = query.ParseSort(*q.Sort)
	}
	if q.Search != nil {
		wanted.Search = *q.Search
	}
	return wanted, nil
}

func (q *ListQuery) run(ctx context.Context, kind string, offset, limit int) (found []string, fetched, total int, err error) {
	entity, err := readable(ctx, kind)
	if err != nil {
		return nil, 0, 0, err
	}
	wanted, err := q.build(offset, limit)
	if err != nil {
		return nil, 0, 0, err
	}
	ids, total, err := query.List(ctx, entity, wanted)
	if err != nil {
		return nil, 0, 0, err
	}
	items, err := records.Listed(ctx, entity, ids)
	if err != nil {
		return nil, 0, 0, err
	}
	found = make([]string, len(items))
	for index, item := range items {
		if found[index], err = encoded(item); err != nil {
			return nil, 0, 0, err
		}
	}
	return found, len(ids), total, nil
}

func (c *call) listRecords(ctx context.Context, kind string, wanted ListQuery) (*Page, error) {
	size := min(numbered(wanted.PerPage, usualPage), largestPage)
	found, _, total, err := wanted.run(ctx, kind, (numbered(wanted.Page, 1)-1)*size, size)
	return &Page{Records: found, Total: total}, err
}

func (c *call) iterateRecords(ctx context.Context, kind string, wanted ListQuery, cursor *string) ([]any, error) {
	offset := 0
	if cursor != nil {
		written, prefixed := strings.CutPrefix(*cursor, cursorPrefix)
		parsed, err := strconv.Atoi(written)
		if !prefixed || err != nil || parsed < 0 {
			return nil, invalid("the cursor is invalid")
		}
		offset = parsed
	}
	if wanted.Sort == nil {
		oldest := "created_at"
		wanted.Sort = &oldest
	}
	size := min(numbered(wanted.PerPage, largestPage), largestPage)
	found, fetched, total, err := wanted.run(ctx, kind, offset, size)
	if err != nil {
		return nil, err
	}
	var next *string
	if fetched == size && offset+fetched < total {
		following := cursorPrefix + strconv.Itoa(offset+fetched)
		next = &following
	}
	return []any{found, next}, nil
}

func (c *call) aggregateRecords(ctx context.Context, written string) (string, error) {
	var wanted query.Aggregate
	if err := payload.Decode([]byte(written), &wanted); err != nil {
		return "", invalid("invalid aggregate query: %s", err)
	}
	result, err := query.RunAggregate(ctx, &wanted)
	if err != nil {
		return "", err
	}
	return encoded(result)
}

func input(entity *record.Entity, written string) (*records.Input, error) {
	if _, err := parse(written); err != nil {
		return nil, err
	}
	return records.ReadBody(entity, json.RawMessage(written))
}

func (c *call) reasoned(ctx context.Context) context.Context { return change.WithReason(ctx, c.reason) }

func stored(ctx context.Context, entity *record.Entity, id string) (string, error) {
	item, err := records.Load(ctx, entity, id)
	if err != nil {
		return "", err
	}
	if item == nil {
		item = record.Values{"id": id, "record_type": entity.Type}
	}
	return encoded(item)
}

func createRecord(ctx context.Context, kind, values string) (string, error) {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return "", err
	}
	written, err := input(entity, values)
	if err != nil {
		return "", err
	}
	id, err := records.Create(ctx, entity, written)
	if err != nil {
		return "", err
	}
	return stored(ctx, entity, id)
}

func updateRecord(ctx context.Context, kind, written, values string, expected *time.Time) (*record.Entity, string, error) {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return nil, "", err
	}
	id, err := recordID(written)
	if err != nil {
		return nil, "", err
	}
	changed, err := input(entity, values)
	if err != nil {
		return nil, "", err
	}
	if expected != nil {
		changed.Expected = expected
	}
	return entity, id, records.Update(ctx, entity, id, changed)
}

func deleteRecord(ctx context.Context, kind, written string) error {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return err
	}
	id, err := recordID(written)
	if err != nil {
		return err
	}
	return records.Delete(ctx, entity, id)
}

func (c *call) createRecord(ctx context.Context, kind, values string) (string, error) {
	if err := c.repeatable(kind, values); err != nil {
		return "", err
	}
	return createRecord(c.reasoned(ctx), kind, values)
}

func (c *call) repeatable(kind, written string) error {
	if !c.retryable {
		return nil
	}
	values, err := parse(written)
	if err != nil {
		return err
	}
	if known, ok := values.(map[string]any); !ok || !c.plugin.Manifest.CreatesByUniqueKey(kind, known) {
		return effectRequired()
	}
	return nil
}

func (c *call) updateRecord(ctx context.Context, kind, id, values string) (string, error) {
	entity, id, err := updateRecord(c.reasoned(ctx), kind, id, values, nil)
	if err != nil {
		return "", err
	}
	return stored(ctx, entity, id)
}

func (c *call) deleteRecord(ctx context.Context, kind, id string) (nothing, error) {
	return nothing{}, deleteRecord(c.reasoned(ctx), kind, id)
}

func version(written string) (*time.Time, error) {
	moment, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(written))
	if err != nil {
		return nil, invalid("expected-updated-at must be an RFC 3339 timestamp")
	}
	return &moment, nil
}

func (c *call) updateRecordIf(ctx context.Context, kind, id, expected, values string) (string, error) {
	moment, err := version(expected)
	if err != nil {
		return "", err
	}
	if _, id, err = updateRecord(c.reasoned(ctx), kind, id, values, moment); err != nil {
		return "", err
	}
	return existing(ctx, kind, id)
}

func (c *call) defineField(ctx context.Context, kind, written string) (string, error) {
	return defineField(ctx, c.plugin.Key, kind, written)
}

func (c *call) can(ctx context.Context, written string) (bool, error) {
	scope, err := access.From(ctx)
	permission := access.Permission(written)
	return err == nil && permission.Valid() && scope.Has(permission), err
}

func (c *call) contractAvailable(ctx context.Context, wanted string) (bool, error) {
	current, err := catalog.Current(ctx)
	if err != nil {
		return false, nil
	}
	provided, err := current.Contracts(ctx, "")
	if err != nil {
		return false, nil
	}
	wanted = strings.TrimSpace(wanted)
	return slices.ContainsFunc(provided, func(contract string) bool { return Satisfies(contract, wanted) }), nil
}

func Satisfies(provided, wanted string) bool {
	return provided == wanted || !strings.Contains(wanted, "@") && strings.HasPrefix(provided, wanted+"@")
}
