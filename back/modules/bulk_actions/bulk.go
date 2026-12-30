package bulk_actions

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/exports"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/query"
	"aphel/text"
)

const (
	operationType = "bulk_actions.bulk_operation"
	runKind       = "bulk.run"

	codeNotFound     = "bulk_operation_not_found"
	codeNotSupported = "bulk_not_supported"
	codeTooLarge     = "bulk_too_large"
	codeEmpty        = "bulk_empty_selection"

	eventRequested = "bulk_operation.requested"
	eventCompleted = "bulk_operation.completed"
	eventFailed    = "bulk_operation.failed"

	mostInline     = 200
	mostRecords    = 10_000
	recordsAtOnce  = 500
	mostExported   = 100
	longestReason  = 500
	genericFailure = "the bulk operation could not be completed"
)

const (
	assignOwner = "assign_owner"
	setField    = "set_field"
	addTag      = "add_tag"
	removeTag   = "remove_tag"
	moveStage   = "move_stage"
	enroll      = "enroll_in_sequence"
	archive     = "archive"
	unarchive   = "unarchive"
	erase       = "delete"
)

type action struct {
	Kind   string
	Target string
	Field  string
	Value  any
	Custom bool
}

var targets = map[string]string{assignOwner: "owner_id", addTag: "tag_id", removeTag: "tag_id", moveStage: "stage_id", enroll: "sequence_id"}

var actionKinds = []string{assignOwner, setField, addTag, removeTag, moveStage, enroll, archive, unarchive, erase}

func (a *action) accept(content any, saved bool) error {
	written, isObject := content.(map[string]any)
	if !isObject {
		return errors.New("invalid type: expected internally tagged enum BulkActionRequest")
	}
	kind, given := written["action"].(string)
	if !given {
		return errors.New("missing field `action`")
	}
	if !slices.Contains(actionKinds, kind) {
		return &payload.Misplaced{Key: "action", Problem: payload.UnknownChoice(kind, actionKinds)}
	}
	known := []string{"action"}
	text := func(key string, target *string) error {
		known = append(known, key)
		value, present := written[key]
		if !present {
			return fmt.Errorf("missing field `%s`", key)
		}
		chosen, isText := value.(string)
		if !isText {
			return errors.New("invalid type: expected a string")
		}
		*target = chosen
		return nil
	}
	*a = action{Kind: kind}
	if key := targets[kind]; key != "" {
		if err := text(key, &a.Target); err != nil {
			return err
		}
	}
	if kind == setField {
		if err := text("field", &a.Field); err != nil {
			return err
		}
		known, a.Value = append(known, "value"), written["value"]
		if saved {
			known = append(known, "custom")
			a.Custom, _ = written["custom"].(bool)
		}
	}
	for key := range written {
		if len(known) > 1 && !slices.Contains(known, key) {
			return fmt.Errorf("unknown field `%s`", key)
		}
	}
	return nil
}

func (a *action) Accept(content any) error { return a.accept(content, false) }

func (a *action) UnmarshalJSON(content []byte) error {
	var written any
	if err := payload.Decode(content, &written); err != nil {
		return err
	}
	return a.accept(written, true)
}

func (a action) MarshalJSON() ([]byte, error) {
	written := map[string]any{"action": a.Kind}
	if key := targets[a.Kind]; key != "" {
		written[key] = a.Target
	}
	if a.Kind == setField {
		written["field"], written["value"], written["custom"] = a.Field, a.Value, a.Custom
	}
	return json.Marshal(written)
}

type criteria struct {
	Filter   *query.Filter  `json:"filter,omitempty"`
	Search   *string        `json:"search,omitempty"`
	Archived query.Archived `json:"archived,default"`
}

type selection struct {
	Type  string    `json:"type"`
	IDs   []string  `json:"ids,omitempty"`
	Query *criteria `json:"query,omitempty"`
}

func unique(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			kept = append(kept, id)
		}
	}
	return kept
}

func chosen(ids []string) selection { return selection{Type: "ids", IDs: ids} }

func (c *criteria) page(offset, limit int) *query.Query {
	return &query.Query{Filter: c.Filter, Search: httpapi.Trimmed(c.Search), Archived: c.Archived, Offset: offset, Limit: limit}
}

type queryRequest struct {
	payload.Strict
	Filter   *query.Filter `json:"filter"`
	Search   *string       `json:"search"`
	Archived *string       `json:"archived"`
}

type selectionRequest struct {
	payload.Strict
	IDs   *[]string     `json:"ids"`
	Query *queryRequest `json:"query"`
}

type startRequest struct {
	payload.Strict
	RecordType string           `json:"record_type"`
	Action     action           `json:"action"`
	Selection  selectionRequest `json:"selection"`
}

type exportRequest struct {
	payload.Strict
	RecordType string           `json:"record_type"`
	Format     exports.Format   `json:"format"`
	Columns    []string         `json:"columns,default"`
	Selection  selectionRequest `json:"selection"`
}

func (r *selectionRequest) selection() (selection, error) {
	invalid := func(field, message string) (selection, error) {
		return selection{}, fault.Field("invalid selection", field, message)
	}
	switch {
	case r.IDs != nil && r.Query == nil:
		ids := make([]string, 0, len(*r.IDs))
		for _, written := range *r.IDs {
			id, valid := clock.ParseID(strings.TrimSpace(written))
			if !valid {
				return invalid("selection.ids", "must be a list of record ids")
			}
			ids = append(ids, id)
		}
		return chosen(unique(ids)), nil
	case r.IDs == nil && r.Query != nil:
		asked := criteria{Filter: r.Query.Filter, Archived: query.WithoutArchived}
		if search := httpapi.Trimmed(r.Query.Search); search != "" {
			asked.Search = &search
		}
		switch archived := query.Archived(httpapi.Trimmed(r.Query.Archived)); archived {
		case "":
		case query.WithoutArchived, query.WithArchived, query.OnlyArchived:
			asked.Archived = archived
		default:
			return invalid("selection.query.archived", "must be exclude, include or only")
		}
		return selection{Type: "query", Query: &asked}, nil
	}
	return invalid("selection", "must have either ids or query")
}

type status string

const (
	queued    status = "queued"
	running   status = "running"
	completed status = "completed"
	failed    status = "failed"

	succeededItem = "succeeded"
	skippedItem   = "skipped"
	failedItem    = "failed"
)

type operation struct {
	ID            string        `db:"id,key"`
	RecordType    string        `db:"record_type,fixed"`
	Kind          string        `db:"action,fixed"`
	Action        action        `db:"params,fixed"`
	Selection     selection     `db:"selection"`
	Status        status        `db:"status"`
	Total         int           `db:"total"`
	Processed     int           `db:"processed"`
	Succeeded     int           `db:"succeeded"`
	Skipped       int           `db:"skipped"`
	Failed        int           `db:"failed"`
	FailureReason *string       `db:"failure_reason"`
	RequestedBy   string        `db:"requested_by,fixed"`
	CreatedAt     clock.Moment  `db:"created_at,fixed"`
	UpdatedAt     clock.Moment  `db:"updated_at"`
	FinishedAt    *clock.Moment `db:"finished_at"`
}

type view struct {
	ID            string        `json:"id"`
	RecordType    string        `json:"record_type"`
	Kind          string        `json:"action"`
	Params        action        `json:"params"`
	Status        status        `json:"status"`
	Background    bool          `json:"background"`
	Total         int           `json:"total"`
	Processed     int           `json:"processed"`
	Succeeded     int           `json:"succeeded"`
	Skipped       int           `json:"skipped"`
	Failed        int           `json:"failed"`
	FailureReason *string       `json:"failure_reason"`
	RequestedBy   string        `json:"requested_by"`
	CreatedAt     clock.Moment  `json:"created_at"`
	UpdatedAt     clock.Moment  `json:"updated_at"`
	FinishedAt    *clock.Moment `json:"finished_at"`
}

func (o *operation) shown() view {
	return view{
		ID: o.ID, RecordType: o.RecordType, Kind: o.Kind, Params: o.Action, Status: o.Status, Background: o.Total > mostInline,
		Total: o.Total, Processed: o.Processed, Succeeded: o.Succeeded, Skipped: o.Skipped, Failed: o.Failed, FailureReason: o.FailureReason,
		RequestedBy: o.RequestedBy, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt, FinishedAt: o.FinishedAt,
	}
}

func (o *operation) finished() bool { return o.Status == completed || o.Status == failed }

func (o *operation) ref() *change.Ref { return &change.Ref{Type: operationType, ID: o.ID} }

type item struct {
	RecordID string  `json:"record_id"`
	Outcome  string  `json:"outcome"`
	Code     *string `json:"code"`
	Message  *string `json:"message"`
}

func outcomeOf(id string, err error) item {
	if err == nil {
		return item{RecordID: id, Outcome: succeededItem}
	}
	problem := fault.From(err)
	code, message, outcome := problem.Code, problem.Public(), skippedItem
	internal := problem.Kind == fault.Internal || problem.Kind == fault.Persistence
	switch {
	case internal:
		message = genericFailure
	case len(problem.Fields) > 0:
		messages := make([]string, len(problem.Fields))
		for index, known := range problem.Fields {
			messages[index] = known.Field + ": " + known.Message
		}
		message = strings.Join(messages, "; ")
	}
	uncoded := map[fault.Kind]string{fault.Validation: "validation_failed", fault.Forbidden: "permission_denied", fault.NotFound: "not_found", fault.Conflict: "conflict"}
	switch {
	case internal, code == "" && uncoded[problem.Kind] == "", code != "" && problem.Details != nil:
		code, outcome = "internal_error", failedItem
	case code == "" && len(problem.Fields) > 0:
		code = "invalid_fields"
	case code == "":
		code = uncoded[problem.Kind]
	}
	message = text.Cut(message, longestReason)
	return item{RecordID: id, Outcome: outcome, Code: &code, Message: &message}
}
