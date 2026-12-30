package assignment

import (
	"context"
	"maps"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/assignment"
	"aphel/database"
	"aphel/fault"
	"aphel/native"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

type source string

const (
	fromAutomation source = "automation"
	fromBooking    source = "booking"
	fromPlugin     source = "plugin"
)

func (source) Choices() []string {
	return []string{string(fromAutomation), "incoming_webhook", "import", string(fromBooking), "lead_form", string(fromPlugin), "setting"}
}

const (
	ruleInactive = "rule_inactive"
	noRoute      = "no_route"
	noMember     = "no_eligible_member"
)

type assignee map[string]any

type writer func(ctx context.Context, tx *database.Tx, values assignee) (*change.Ref, error)

type request struct {
	rule       string
	kind       string
	record     *change.Ref
	values     map[string]any
	source     source
	key        *string
	ownerField string
	write      writer
}

type outcome struct {
	selection
	recipient *recipient
	team      *string
	reused    bool
	skipped   string
}

func (o *outcome) user() *string {
	if o.recipient == nil {
		return nil
	}
	return &o.recipient.UserID
}

func teamField(ctx context.Context, kind string) (string, error) {
	entity, err := native.EntityOf(ctx, kind)
	if err != nil {
		return "", err
	}
	if known := ownerField(entity, entity.TeamColumn); known != nil {
		return known.Key, nil
	}
	return "", nil
}

func (r *request) run(ctx context.Context) (done *outcome, err error) {
	id, valid := clock.ParseID(strings.TrimSpace(r.rule))
	if !valid {
		return nil, missing()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		rule, err := lockedRule(ctx, tx, id)
		if err != nil {
			return err
		}
		if rule == nil {
			return missing()
		}
		if rule.RecordType != r.kind {
			return fault.Newf(fault.Validation, "assignment_record_type_mismatch", "the rule distributes %s records, not %s", rule.RecordType, r.kind)
		}
		done, err = r.repeated(ctx, tx)
		if err != nil || done != nil {
			return err
		}
		done, err = r.assign(ctx, tx, rule)
		return err
	})
	return done, err
}

func (r *request) repeated(ctx context.Context, tx *database.Tx) (*outcome, error) {
	if r.key == nil {
		return nil, nil
	}
	known, err := assignedBefore(ctx, tx, *r.key)
	if err != nil || known == nil {
		return nil, err
	}
	_, err = r.write(ctx, tx, assignee{r.ownerField: known.id})
	return &outcome{selection: selection{Kind: byMembers}, recipient: &recipient{UserID: known.id, Name: known.name}, reused: true}, err
}

func (r *request) assign(ctx context.Context, tx *database.Tx, rule *Rule) (*outcome, error) {
	if !rule.Active {
		return &outcome{skipped: ruleInactive}, nil
	}
	now := clock.Now()
	resolved, err := rule.pool(ctx, r.values, now)
	if err != nil {
		return nil, err
	}
	if resolved.Kind == byNobody {
		return &outcome{skipped: noRoute}, nil
	}
	done, given := &outcome{selection: resolved.selection}, assignee{}
	if resolved.Route != nil && rule.Routing.Routes[*resolved.Route].TeamID != nil {
		route := rule.Routing.Routes[*resolved.Route]
		column, err := teamField(ctx, rule.RecordType)
		if err != nil {
			return nil, err
		}
		if column != "" {
			done.team, given[column] = route.TeamID, *route.TeamID
			if route.Queue {
				_, err := r.write(ctx, tx, given)
				return done, err
			}
		}
	}
	if len(resolved.members) == 0 {
		return &outcome{skipped: noMember}, nil
	}
	users := resolved.users()
	counters, err := countersIn(ctx, tx, rule.ID, users, " FOR UPDATE")
	if err != nil {
		return nil, err
	}
	loads, err := rule.loads(ctx, users)
	if err != nil {
		return nil, err
	}
	picked := &assigned{rule: rule, candidates: candidatesOf(resolved.members, counters, loads), record: r.record, source: r.source, key: r.key, at: now}
	chosen := pick(rule.Strategy, picked.candidates, rule.Sequence+1)
	done.recipient = &resolved.members[chosen]
	picked.user, given[r.ownerField] = done.recipient.UserID, done.recipient.UserID
	written, err := r.write(ctx, tx, given)
	if err != nil {
		return nil, err
	}
	if picked.record == nil {
		picked.record = written
	}
	return done, picked.insert(ctx, tx)
}

func pickOnly(context.Context, *database.Tx, assignee) (*change.Ref, error) { return nil, nil }

func updating(ctx context.Context, subject change.Ref) (writer, error) {
	entity, err := native.EntityOf(ctx, subject.Type)
	return func(ctx context.Context, tx *database.Tx, values assignee) (*change.Ref, error) {
		return &subject, records.UpdateIn(ctx, tx, entity, subject.ID, record.Values(values))
	}, err
}

func creating(ctx context.Context, kind string, body map[string]any, created **change.Ref) (writer, error) {
	entity, err := native.EntityOf(ctx, kind)
	return func(ctx context.Context, tx *database.Tx, values assignee) (*change.Ref, error) {
		whole := record.Values{}
		maps.Copy(whole, body)
		maps.Copy(whole, values)
		input, err := records.InputFrom(whole)
		if err != nil {
			return nil, err
		}
		write, err := records.CreateIn(ctx, tx, entity, input)
		if err != nil {
			return nil, err
		}
		*created = &write.Record
		return *created, nil
	}, err
}

func sourceOf(written string) (source, error) {
	for _, known := range source("").Choices() {
		if known == written {
			return source(written), nil
		}
	}
	return "", fault.New(fault.Validation, "", "invalid assignment source")
}

type selector struct{}

func (selector) Options(ctx context.Context, kind string) ([]contract.Option, error) {
	entity, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	if entity, err = owned(ctx, entity.Type); err != nil || entity == nil {
		return nil, err
	}
	rules, err := activeRules(ctx, &kind, 100)
	options := make([]contract.Option, len(rules))
	for index, rule := range rules {
		options[index] = contract.Option{ID: rule.ID, Name: rule.Name}
	}
	return options, err
}

func (selector) Usable(ctx context.Context, id, kind string) (bool, error) {
	rule, err := find(ctx, id)
	if fault.Is(err, codeNotFound) {
		return false, nil
	}
	return err == nil && rule.Active && rule.RecordType == kind, err
}

func tolerated(done *outcome, err error) (*string, error) {
	if fault.Is(err, codeNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return done.user(), nil
}

func (selector) Select(ctx context.Context, rule, kind string, values map[string]any, from, key string) (*string, error) {
	origin, err := sourceOf(from)
	if err != nil {
		return nil, err
	}
	return tolerated((&request{rule: rule, kind: kind, values: values, source: origin, key: &key, write: pickOnly}).run(ctx))
}

func (selector) Assign(ctx context.Context, wanted contract.Request) (*string, error) {
	origin, err := sourceOf(wanted.Source)
	if err != nil {
		return nil, err
	}
	if wanted.Keep != nil {
		kept, err := eligible(ctx, wanted.Rule, wanted.Values, *wanted.Keep)
		if err != nil {
			return nil, err
		}
		if kept {
			return wanted.Keep, nil
		}
	}
	write, err := updating(ctx, wanted.Record)
	if err != nil {
		return nil, err
	}
	return tolerated((&request{
		rule: wanted.Rule, kind: wanted.Record.Type, record: &wanted.Record, values: wanted.Values, source: origin, key: &wanted.IdempotencyKey, ownerField: wanted.OwnerField, write: write,
	}).run(ctx))
}

func eligible(ctx context.Context, id string, values map[string]any, user string) (bool, error) {
	parsed, valid := clock.ParseID(strings.TrimSpace(id))
	if !valid {
		return false, missing()
	}
	rule, err := ruleByID(ctx, parsed)
	if err != nil || rule == nil {
		return false, err
	}
	resolved, err := rule.pool(ctx, values, clock.Now())
	return err == nil && slices.Contains(resolved.users(), user), err
}

func (selector) Create(ctx context.Context, wanted contract.Creation) (*change.Ref, error) {
	origin, err := sourceOf(wanted.Source)
	if err != nil {
		return nil, err
	}
	var created *change.Ref
	write, err := creating(ctx, wanted.RecordType, wanted.Body, &created)
	if err != nil {
		return nil, err
	}
	_, err = tolerated((&request{
		rule: wanted.Rule, kind: wanted.RecordType, values: wanted.Values, source: origin, key: &wanted.IdempotencyKey, ownerField: wanted.OwnerField, write: write,
	}).run(ctx))
	return created, err
}
