package segments

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	contract "aphel/contracts/segments"
	"aphel/crud"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	codeNotFound = "segment_not_found"
	codeTaken    = "segment_name_taken"
	codeTooMany  = "too_many_segments"

	filterField = "segment"

	invalidSegment     = "invalid segment"
	longestName        = 140
	longestDescription = 500
	mostPerType        = 200
)

type Segment struct {
	ID          string       `json:"id" db:"id,key"`
	RecordType  string       `json:"record_type" db:"record_type,fixed"`
	Name        string       `json:"name" db:"name,audit"`
	Description *string      `json:"description" db:"description,audit"`
	Filter      query.Filter `json:"filter" db:"filter,audit"`
	Members     *int         `json:"member_count"`
	CreatedBy   *string      `json:"created_by" db:"created_by,fixed"`
	CreatedAt   clock.Moment `json:"created_at" db:"created_at,fixed"`
	UpdatedAt   clock.Moment `json:"updated_at" db:"updated_at"`
}

type Member struct {
	ID    string  `json:"id"`
	Label *string `json:"label"`
}

type CreateRequest struct {
	_           payload.Strict
	RecordType  string        `json:"record_type"`
	Name        string        `json:"name"`
	Description *string       `json:"description"`
	Filter      *query.Filter `json:"filter"`
}

type UpdateRequest struct {
	_           payload.Strict
	Name        *string                  `json:"name"`
	Description payload.Optional[string] `json:"description"`
	Filter      *query.Filter            `json:"filter"`
}

var resource = &crud.Resource[Segment]{
	Table: segments, Type: contract.RecordType, Event: "segment",
	Payload: func(segment *Segment) any {
		return map[string]any{"name": segment.Name, "record_type": segment.RecordType}
	},
}

func (s *Segment) membership() *query.Filter {
	return query.Where(filterField, query.InSavedFilter, s.ID)
}

func missing() error { return fault.New(fault.NotFound, codeNotFound, "segment was not found") }

func readable(ctx context.Context, kind string) (*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(strings.TrimSpace(kind))
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return entity, scope.Require(entity.Read)
}

func visible(ctx context.Context, written string) (*Segment, *record.Entity, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, nil, missing()
	}
	segment, err := find(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if segment == nil {
		return nil, nil, missing()
	}
	entity, err := readable(ctx, segment.RecordType)
	if err != nil {
		return nil, nil, missing()
	}
	return segment, entity, nil
}

func (s *Segment) counted(ctx context.Context, entity *record.Entity) *Segment {
	if _, total, err := query.List(ctx, entity, &query.Query{Filter: s.membership(), Archived: query.WithoutArchived, Limit: 1}); err == nil {
		s.Members = &total
	}
	return s
}

func list(ctx context.Context, kind string, counts bool) ([]Segment, error) {
	if kind != "" {
		entity, err := readable(ctx, kind)
		if err != nil {
			return nil, err
		}
		kind = entity.Type
	}
	stored, err := ofType(ctx, kind)
	if err != nil {
		return nil, err
	}
	shown := []Segment{}
	for index := range stored {
		entity, err := readable(ctx, stored[index].RecordType)
		if err != nil {
			continue
		}
		if counts {
			stored[index].counted(ctx, entity)
		}
		shown = append(shown, stored[index])
	}
	return shown, nil
}

func show(ctx context.Context, id string) (*Segment, error) {
	segment, entity, err := visible(ctx, id)
	if err != nil {
		return nil, err
	}
	return segment.counted(ctx, entity), nil
}

func named(written string, problems *fault.Problems) string {
	name := strings.TrimSpace(written)
	if length := utf8.RuneCountInString(name); length == 0 || length > longestName {
		problems.Check("name", fmt.Sprintf("must have between 1 and %d characters", longestName))
	}
	return name
}

func described(written *string, problems *fault.Problems) *string {
	if written == nil {
		return nil
	}
	description := strings.TrimSpace(*written)
	if description == "" {
		return nil
	}
	if utf8.RuneCountInString(description) > longestDescription {
		problems.Check("description", fmt.Sprintf("must have at most %d characters", longestDescription))
	}
	return &description
}

func managing(ctx context.Context) (*access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return scope, scope.Require(access.SettingsManage)
}

func ensureFree(ctx context.Context, segment *Segment) error {
	taken, err := nameTaken(ctx, segment)
	if err == nil && taken {
		err = fault.Newf(fault.Conflict, codeTaken, "a segment named %s already exists", segment.Name)
	}
	return err
}

func create(ctx context.Context, request CreateRequest) (*Segment, error) {
	scope, err := managing(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := readable(ctx, request.RecordType)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	segment := &Segment{ID: clock.NewID(), RecordType: entity.Type, CreatedBy: &scope.UserID}
	segment.Name = named(request.Name, &problems)
	segment.Description = described(request.Description, &problems)
	if request.Filter == nil {
		problems.Check("filter", "is required")
	} else {
		segment.Filter = *request.Filter
		found, err := query.CheckSaved(ctx, entity, request.Filter)
		if err != nil {
			return nil, err
		}
		problems = append(problems, found...)
	}
	if err := fields.QueryFailure(invalidSegment, problems); err != nil {
		return nil, err
	}
	if err := ensureFree(ctx, segment); err != nil {
		return nil, err
	}
	known, err := countOf(ctx, entity.Type)
	if err != nil {
		return nil, err
	}
	if known >= mostPerType {
		return nil, fault.Newf(fault.Validation, codeTooMany, "at most %d segments per record type are allowed", mostPerType)
	}
	if err := resource.Create(ctx, segment); err != nil {
		return nil, err
	}
	return segment.counted(ctx, entity), nil
}

func update(ctx context.Context, id string, expected *time.Time, request UpdateRequest) (*Segment, error) {
	if _, err := managing(ctx); err != nil {
		return nil, err
	}
	current, entity, err := visible(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	var problems fault.Problems
	next := *current
	if request.Name != nil {
		next.Name = named(*request.Name, &problems)
	}
	if request.Description.Set {
		next.Description = described(request.Description.Value, &problems)
	}
	if request.Filter != nil {
		next.Filter = *request.Filter
		found, err := query.CheckSaved(ctx, entity, request.Filter)
		if err != nil {
			return nil, err
		}
		problems = append(problems, found...)
	}
	if err := fields.QueryFailure(invalidSegment, problems); err != nil {
		return nil, err
	}
	if len(segments.Changes(current, &next)) == 0 {
		return current.counted(ctx, entity), nil
	}
	if next.Name != current.Name {
		if err := ensureFree(ctx, &next); err != nil {
			return nil, err
		}
	}
	if err := resource.Update(ctx, current, &next); err != nil {
		return nil, err
	}
	return next.counted(ctx, entity), nil
}

func remove(ctx context.Context, id string) error {
	if _, err := managing(ctx); err != nil {
		return err
	}
	segment, _, err := visible(ctx, id)
	if err != nil {
		return err
	}
	return resource.Act(ctx, "deleted", segment, segments.Changes(segment, nil), dropped)
}

func members(ctx context.Context, id string, wanted *query.Query) ([]Member, int, error) {
	segment, entity, err := visible(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	membership := segment.membership()
	if wanted.Filter != nil {
		membership = query.And(*membership, *wanted.Filter)
	}
	wanted.Filter = membership
	ids, total, err := query.List(ctx, entity, wanted)
	if err != nil {
		return nil, 0, err
	}
	titles, err := records.Titles(ctx, entity, ids)
	listed := make([]Member, len(ids))
	for index, id := range ids {
		listed[index].ID = id
		if title, known := titles[id]; known {
			listed[index].Label = &title
		}
	}
	return listed, total, err
}
