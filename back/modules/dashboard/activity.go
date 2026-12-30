package dashboard

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/fault"
	"aphel/fields"
	"aphel/files"
	"aphel/httpapi"
	"aphel/module"
	"aphel/record"
	"aphel/records"
)

const (
	usualPage   = 25
	largestPage = 50
	longestDays = 365
	eventsAtOne = 100
	mostRounds  = 8
)

var cursorID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

type EventRecord struct {
	Type  string  `json:"record_type"`
	ID    string  `json:"record_id"`
	Title *string `json:"title"`
}

type Event struct {
	ID         string          `json:"id"`
	Type       string          `json:"event_type"`
	OccurredAt string          `json:"occurred_at"`
	Actor      *files.User     `json:"actor"`
	Record     *EventRecord    `json:"record"`
	Payload    json.RawMessage `json:"payload"`

	at   time.Time
	link *dashboard.Target
}

type cursor struct {
	at time.Time
	id string
}

func (e *Event) cursor() *cursor { return &cursor{e.at, e.ID} }

func (c *cursor) String() string { return strconv.FormatInt(c.at.UnixMicro(), 10) + ":" + c.id }

func parseCursor(written string) *cursor {
	micros, id, _ := strings.Cut(written, ":")
	at, err := strconv.ParseInt(micros, 10, 64)
	if err != nil || !cursorID.MatchString(id) {
		return nil
	}
	return &cursor{time.UnixMicro(at).UTC(), id}
}

type eventsRequest struct {
	actors     []string
	recordType *string
	since      *time.Time
	before     *cursor
	limit      int
}

type eventsPage struct {
	events    []*Event
	next      *cursor
	exhausted bool
}

func readableTypes(ctx context.Context, scope *access.Scope) ([]*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var readable []*record.Entity
	for _, entity := range registry.All() {
		if scope.Has(entity.Read) {
			readable = append(readable, entity)
		}
	}
	return readable, nil
}

func recentEvents(ctx context.Context, request *eventsRequest) (*eventsPage, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	readable, err := readableTypes(ctx, scope)
	if err != nil || len(readable) == 0 {
		return &eventsPage{exhausted: true}, err
	}
	declared, err := module.Extensions[dashboard.EventScope](ctx)
	if err != nil {
		return nil, err
	}
	owners := make(map[string]dashboard.EventScope, len(declared))
	for _, owner := range declared {
		owners[owner.RecordType()] = owner
	}
	events, err := selectEvents(ctx, request, readable, owners)
	if err != nil {
		return nil, err
	}
	page := &eventsPage{events: events, exhausted: len(events) < request.limit}
	if len(events) > 0 {
		page.next = events[len(events)-1].cursor()
	}
	if err := maskEvents(ctx, scope, events); err != nil {
		return nil, err
	}
	if err := followOwners(ctx, events, owners); err != nil {
		return nil, err
	}
	return page, nameRecords(ctx, events)
}

func maskEvents(ctx context.Context, scope *access.Scope, events []*Event) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	policies := map[string]*fields.Policy{}
	for _, event := range events {
		var entity *record.Entity
		if event.link != nil {
			entity = registry.Find(event.link.RecordType)
		}
		if entity == nil {
			event.Payload = nil
			continue
		}
		policy := policies[entity.Type]
		if policy == nil {
			if policy, err = fields.PolicyFor(ctx, scope, entity); err != nil {
				return err
			}
			policies[entity.Type] = policy
		}
		if event.Payload, err = policy.MaskEvent(event.Type, event.Payload); err != nil {
			return err
		}
	}
	return nil
}

func followOwners(ctx context.Context, events []*Event, owners map[string]dashboard.EventScope) error {
	for kind, owner := range owners {
		var ids []string
		for _, event := range events {
			if event.link != nil && event.link.RecordType == kind {
				ids = append(ids, event.link.RecordID)
			}
		}
		targets, err := owner.Targets(ctx, ids)
		if err != nil {
			return err
		}
		for _, event := range events {
			if event.link == nil || event.link.RecordType != kind {
				continue
			}
			if target, found := targets[event.link.RecordID]; found {
				event.link = &target
			} else {
				event.link = nil
			}
		}
	}
	return nil
}

func nameRecords(ctx context.Context, events []*Event) error {
	linked := map[string][]string{}
	for _, event := range events {
		if event.link != nil {
			linked[event.link.RecordType] = append(linked[event.link.RecordType], event.link.RecordID)
		}
	}
	for kind, ids := range linked {
		labels, err := records.Labels(ctx, kind, ids)
		if err != nil {
			return err
		}
		for _, event := range events {
			if event.link == nil || event.link.RecordType != kind {
				continue
			}
			if label, visible := labels[event.link.RecordID]; visible {
				event.Record = &EventRecord{kind, event.link.RecordID, label.Title}
			}
		}
	}
	return nil
}

type activityQuery struct {
	Cursor     *string `query:"cursor"`
	Size       *uint32 `query:"per_page"`
	Days       *uint32 `query:"days"`
	RecordType *string `query:"record_type"`
	Actor      *string `query:"actor_id"`
}

type activityPage struct {
	Data []*Event `json:"data"`
	Meta struct {
		Next *string `json:"next_cursor"`
	} `json:"meta"`
}

func (q *activityQuery) request() (request *eventsRequest, size int, err error) {
	var problems fault.Problems
	request, size = &eventsRequest{limit: eventsAtOne}, usualPage
	if q.Size != nil {
		if size = int(*q.Size); size < 1 || size > largestPage {
			problems.Check("per_page", "must be between 1 and 50")
		}
	}
	if q.Days != nil {
		if *q.Days < 1 || *q.Days > longestDays {
			problems.Check("days", "must be between 1 and 365")
		}
		request.since = new(clock.Now().Add(-time.Duration(*q.Days) * 24 * time.Hour))
	}
	if written := httpapi.Trimmed(q.Cursor); written != "" {
		if request.before = parseCursor(written); request.before == nil {
			problems.Check("cursor", "is not a valid cursor")
		}
	}
	request.recordType = q.RecordType
	if q.Actor != nil {
		request.actors = []string{*q.Actor}
	}
	return request, size, problems.Failure("invalid activity query")
}

func followedEvents(ctx context.Context, scopes []dashboard.ActivityScope, events []*Event) ([]*Event, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	var targets []dashboard.Target
	for _, event := range events {
		if event.Record != nil {
			targets = append(targets, *event.link)
		}
	}
	followed := map[dashboard.Target]bool{}
	for _, known := range scopes {
		found, err := known.Followed(ctx, scope.UserID, targets)
		if err != nil {
			return nil, err
		}
		for target, follows := range found {
			followed[target] = followed[target] || follows
		}
	}
	var kept []*Event
	for _, event := range events {
		if event.Record != nil && followed[*event.link] {
			kept = append(kept, event)
		}
	}
	return kept, nil
}

func followedActivity(ctx context.Context, query *activityQuery) (*activityPage, error) {
	request, size, err := query.request()
	if err != nil {
		return nil, err
	}
	answer := &activityPage{Data: []*Event{}}
	scopes, err := module.Extensions[dashboard.ActivityScope](ctx)
	if err != nil || len(scopes) == 0 {
		return answer, err
	}
	for range mostRounds {
		page, err := recentEvents(ctx, request)
		if err != nil {
			return nil, err
		}
		kept, err := followedEvents(ctx, scopes, page.events)
		if err != nil {
			return nil, err
		}
		answer.Data = append(answer.Data, kept...)
		request.before = page.next
		if page.exhausted {
			request.before = nil
		}
		if len(answer.Data) > size || page.exhausted {
			break
		}
	}
	if len(answer.Data) > size {
		answer.Data = answer.Data[:size]
		request.before = answer.Data[size-1].cursor()
	}
	if request.before != nil {
		answer.Meta.Next = new(request.before.String())
	}
	return answer, nil
}
