package segments

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"aphel/contracts/configuration"
	contract "aphel/contracts/segments"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/objects/settings"
	"aphel/query"
)

var Module = module.Module{
	Key:         contract.Key,
	Name:        "Segments",
	Description: "Named dynamic filters of records, usable as the in_saved_filter filter condition",
	Tables:      []string{"segments"},
	Contracts:   []module.Contract{contract.Contract},
	Routes:      routes,
	Extensions: []any{
		contract.TargetReader(targets{}), &query.SavedFilters{Field: filterField, Find: source}, settings.TypedTable("segments"),
		&configuration.References{Kind: contract.RecordType, Keys: keys}, listOperation, showOperation, membersOperation,
	},
	Migrations: []module.Migration{{Version: 1, Description: "create segments", File: "0001_create_segments.sql"}},
}

type listing struct {
	RecordType *string `json:"record_type" query:"record_type"`
	Counts     *bool   `json:"counts" query:"counts"`
}

func (l *listing) read(ctx context.Context) ([]Segment, error) {
	return list(ctx, httpapi.Trimmed(l.RecordType), l.Counts != nil && *l.Counts)
}

func windowed[T any](rows []T, offset, limit int) []T {
	offset = min(offset, len(rows))
	return rows[offset:min(offset+limit, len(rows))]
}

func routes(r *httpapi.Group) {
	r.Get("/segments", answerList)
	r.Post("/segments", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CreateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), request))
	})
	r.Get("/segments/{segment_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(show(r.Context(), r.PathValue("segment_id")))
	})
	r.Patch("/segments/{segment_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[UpdateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("segment_id"), expected, request))
	})
	r.Delete("/segments/{segment_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("segment_id")))
	})
	r.Get("/segments/{segment_id}/members", answerMembers)
}

func answerList(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.Query[listing](r)
	if err != nil {
		return err
	}
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	found, err := wanted.read(r.Context())
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, len(found), windowed(found, page.Offset(), page.Size))
}

func answerMembers(w http.ResponseWriter, r *http.Request) error {
	wanted, page, err := query.FromRequest(r)
	if err != nil {
		return err
	}
	found, total, err := members(r.Context(), r.PathValue("segment_id"), wanted)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

type page[T any] struct {
	Data  []T `json:"data"`
	Total int `json:"total"`
}

type listInput struct {
	listing
	module.Window
}

type identified struct {
	ID string `json:"id"`
}

type membersInput struct {
	module.Window
	ID       string          `json:"id"`
	Filter   json.RawMessage `json:"filter,default"`
	Sort     *string         `json:"sort"`
	Search   *string         `json:"search"`
	Archived *string         `json:"archived"`
}

func (i *membersInput) query() (*query.Query, error) {
	var problems fault.Problems
	wanted := &query.Query{Archived: query.WithoutArchived}
	wanted.Offset, wanted.Limit = i.Bounds()
	if len(i.Filter) > 0 && string(i.Filter) != "null" {
		filter, err := query.ReadFilter(i.Filter)
		if err != nil {
			problems.Check("filter", "must be a filter group or condition")
		}
		wanted.Filter = filter
	}
	if written := httpapi.Trimmed(i.Archived); written != "" {
		wanted.Archived = query.Archived(written)
		if !slices.Contains(wanted.Archived.Choices(), written) {
			problems.Check("archived", "must be exclude, include or only")
		}
	}
	if i.Sort != nil {
		wanted.Sort = query.ParseSort(*i.Sort)
	}
	if i.Search != nil {
		wanted.Search = strings.TrimSpace(*i.Search)
	}
	return wanted, problems.Failure("invalid query")
}

var listOperation = module.Handle(module.Operation[listInput, page[Segment]]{Key: "segments.list"}, module.Spec{
	Description: "Segments of the record types the actor can read: { record_type?, counts?, page?, per_page? } -> { data, total }",
	Effect:      module.Reads,
}, func(ctx context.Context, input listInput) (page[Segment], error) {
	found, err := input.read(ctx)
	offset, limit := input.Bounds()
	return page[Segment]{windowed(found, offset, limit), len(found)}, err
})

var showOperation = module.Handle(module.Operation[identified, *Segment]{Key: "segments.get"}, module.Spec{
	Description: "One segment with its member count: { id }", Effect: module.Reads,
}, func(ctx context.Context, input identified) (*Segment, error) { return show(ctx, input.ID) })

var membersOperation = module.Handle(module.Operation[membersInput, page[Member]]{Key: "segments.members"}, module.Spec{
	Description: "Records of a segment visible to the actor: { id, filter? (filter AST), sort? (e.g. -created_at,name), search?, archived?: exclude|include|only, page?, per_page? } -> { data, total }",
	Effect:      module.Reads,
}, func(ctx context.Context, input membersInput) (page[Member], error) {
	wanted, err := input.query()
	if err != nil {
		return page[Member]{}, err
	}
	found, total, err := members(ctx, input.ID, wanted)
	return page[Member]{append([]Member{}, found...), total}, err
})

type targets struct{}

func (targets) Target(ctx context.Context, id string) (recordType string, found bool, err error) {
	segment, _, err := visible(ctx, id)
	if known, err := module.Exists(err); err != nil || !known {
		return "", false, err
	}
	_, enabled, err := module.EnabledEntity(ctx, segment.RecordType)
	if err != nil || !enabled {
		return "", false, err
	}
	return segment.RecordType, true, nil
}
