package approvals

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

const (
	codeRequestMissing = "approval_request_not_found"
	codeNotApprover    = "approval_not_approver"
	codeNotPending     = "approval_not_pending"
	codeNotRevocable   = "approval_not_revocable"
	codeRecordMissing  = "record_not_found"

	invalidRequest = "invalid approval request"
	longestComment = 2_000
)

type decision string

const (
	approved decision = "approved"
	rejected decision = "rejected"
)

type snapshot struct {
	Position int          `json:"position"`
	Name     *string      `json:"name,default"`
	Kind     approverKind `json:"approver_kind"`
	UserID   *string      `json:"approver_user_id,default"`
	RoleID   *string      `json:"approver_role_id,default"`
	Rule     rule         `json:"rule"`
}

type approver struct {
	RequestID string
	Step      int
	UserID    string
	Decision  *decision
	Comment   *string
	DecidedAt *clock.Moment
}

type request struct {
	ID            string           `db:"id,key"`
	PolicyID      *string          `db:"policy_id,fixed"`
	PolicyKey     *string          `db:"policy_key" read:"(SELECT p.key FROM approval_policies p WHERE p.id = approval_requests.policy_id)"`
	PolicyName    string           `db:"policy_name,fixed"`
	RecordType    string           `db:"record_type,fixed"`
	RecordID      string           `db:"record_id,fixed"`
	Moment        approvals.Moment `db:"moment,fixed"`
	TargetID      *string          `db:"target_id,fixed"`
	PolicyVersion *int             `db:"policy_version,fixed"`
	Status        approvals.Status `db:"status"`
	Step          int              `db:"current_step"`
	Steps         []snapshot       `db:"steps,fixed"`
	Locked        []string         `db:"locked_fields,fixed"`
	Comment       *string          `db:"comment,fixed"`
	RequestedBy   *string          `db:"requested_by,fixed"`
	RequestedAt   clock.Moment     `db:"requested_at,fixed"`
	DueAt         *clock.Moment    `db:"due_at,fixed"`
	ResolvedAt    *clock.Moment    `db:"resolved_at"`
	ResolvedBy    *string          `db:"resolved_by"`
	Resolution    *string          `db:"resolution_comment"`
	ConsumedAt    *clock.Moment    `db:"consumed_at"`
	UpdatedAt     clock.Moment     `db:"updated_at"`
	Approvers     []approver
}

func actingUser(scope *access.Scope) *string {
	if id, valid := clock.ParseID(scope.UserID); valid {
		return &id
	}
	return nil
}

func (r *request) subject() change.Ref { return change.Ref{Type: r.RecordType, ID: r.RecordID} }

func (r *request) unused() bool { return r.Status == approvals.Approved && r.ConsumedAt == nil }

func (r *request) of(known *policy) bool { return r.PolicyID != nil && *r.PolicyID == known.ID }

func (r *request) allows(known *policy) bool {
	return r.unused() && r.PolicyVersion != nil && *r.PolicyVersion == known.Version
}

func (r *request) requestedBy(user string) bool {
	return r.RequestedBy != nil && *r.RequestedBy == user
}

func (r *request) awaits(user string) bool {
	for _, known := range r.Approvers {
		if known.Step == r.Step && known.UserID == user && known.Decision == nil {
			return r.Status == approvals.Pending
		}
	}
	return false
}

func (r *request) contract() approvals.Request {
	shown := approvals.Request{
		ID: r.ID, PolicyID: noRecord, PolicyName: r.PolicyName, Record: r.subject(), Moment: r.Moment, TargetID: r.TargetID,
		Status: r.Status, CurrentStep: r.Step, LockedFields: r.Locked,
	}
	set(&shown.PolicyID, r.PolicyID)
	if r.ResolvedAt != nil {
		shown.ResolvedAt = &r.ResolvedAt.Time
	}
	return shown
}

func missingRequest() error {
	return fault.New(fault.NotFound, codeRequestMissing, "approval request was not found")
}

func missingRecord() error {
	return fault.New(fault.NotFound, codeRecordMissing, "record was not found")
}

func commentOf(written *string, problems *fault.Problems) *string {
	comment := filled(written)
	if comment != nil && utf8.RuneCountInString(*comment) > longestComment {
		problems.Check("comment", fmt.Sprintf("must have at most %d characters", longestComment))
	}
	return comment
}

func parseRecord(kind, written string) (subject change.Ref, err error) {
	subject.Type = strings.TrimSpace(kind)
	if !record.ValidType(subject.Type) {
		return subject, fault.Field(invalidRequest, "record_type", "must be a record type")
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if subject.ID = id; !valid {
		return subject, fault.Field(invalidRequest, "record_id", "must be a valid id")
	}
	return subject, nil
}

func readable(ctx context.Context, subject change.Ref) (bool, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return false, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return false, err
	}
	entity := registry.Find(subject.Type)
	if entity == nil || !scope.Has(entity.Read) {
		return false, nil
	}
	allowed, err := reachable(ctx, entity, subject.ID)
	return allowed, err
}

func ensureReadable(ctx context.Context, subject change.Ref) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	entity, err := registry.Require(subject.Type)
	if err != nil {
		return err
	}
	allowed, err := reachable(ctx, entity, subject.ID)
	if err == nil && !allowed {
		err = missingRecord()
	}
	return err
}

type requestsQuery struct {
	RecordType *string           `query:"record_type"`
	RecordID   *string           `query:"record_id"`
	Box        *string           `query:"box"`
	Status     *approvals.Status `query:"status"`
	Moment     *string           `query:"moment"`
}

type wantedRequests struct {
	subject               *change.Ref
	awaiting, requestedBy string
	status                approvals.Status
	moment                approvals.Moment
}

func (q *requestsQuery) wanted(ctx context.Context) (*wantedRequests, error) {
	wanted := &wantedRequests{}
	set(&wanted.status, q.Status)
	if moment := httpapi.Trimmed(q.Moment); moment != "" {
		known, err := momentOf(ctx, moment)
		if err != nil {
			return nil, err
		}
		if known == nil {
			return nil, fault.Field(invalidRequest, "moment", "is not a known approval moment")
		}
		wanted.moment = known.Moment
	}
	if (q.RecordType == nil) != (q.RecordID == nil) {
		return nil, fault.Field(invalidRequest, "record_id", "record_type and record_id must be sent together")
	}
	if q.RecordType != nil {
		subject, err := parseRecord(*q.RecordType, *q.RecordID)
		if err != nil {
			return nil, err
		}
		wanted.subject = &subject
		return wanted, ensureReadable(ctx, subject)
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	switch httpapi.Trimmed(q.Box) {
	case "", "pending_for_me":
		wanted.awaiting, wanted.status = scope.UserID, approvals.Pending
	case "requested_by_me":
		wanted.requestedBy = scope.UserID
	case "all":
		return wanted, scope.Require(manage)
	default:
		return nil, fault.Field(invalidRequest, "box", "must be pending_for_me, requested_by_me or all")
	}
	return wanted, nil
}

func listRequests(ctx context.Context, asked *requestsQuery, page httpapi.Page) ([]shownRequest, int, error) {
	wanted, err := asked.wanted(ctx)
	if err != nil {
		return nil, 0, err
	}
	found, total, err := requestsLike(ctx, wanted, page)
	if err != nil {
		return nil, 0, err
	}
	shown, err := show(ctx, found)
	return shown, total, err
}

func getRequest(ctx context.Context, written string) (*shownRequest, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missingRequest()
	}
	known, err := findRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	if known == nil {
		return nil, missingRequest()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	involved := known.requestedBy(scope.UserID) || known.decides(scope.UserID) || scope.Has(manage)
	if !involved {
		if involved, err = readable(ctx, known.subject()); err != nil {
			return nil, err
		}
	}
	if !involved {
		return nil, missingRequest()
	}
	return showOne(ctx, known)
}

func (r *request) decides(user string) bool {
	for _, known := range r.Approvers {
		if known.UserID == user {
			return true
		}
	}
	return false
}

type submission struct {
	_          payload.Strict
	RecordType string  `json:"record_type"`
	RecordID   string  `json:"record_id"`
	Moment     string  `json:"moment"`
	TargetID   *string `json:"target_id"`
	Comment    *string `json:"comment"`
	PolicyKey  *string `json:"policy_key"`
}

type submitted struct {
	Outcome  string         `json:"outcome"`
	Requests []shownRequest `json:"requests"`
}

func submitRequest(ctx context.Context, sent *submission) (*submitted, error) {
	subject, err := parseRecord(sent.RecordType, sent.RecordID)
	if err != nil {
		return nil, err
	}
	known, err := momentOf(ctx, sent.Moment)
	if err != nil {
		return nil, err
	}
	if known == nil {
		return nil, fault.Field(invalidRequest, "moment", "must be a known approval moment")
	}
	wanted := approvals.Submission{Checkpoint: approvals.Checkpoint{Record: subject, Moment: known.Moment}, Comment: sent.Comment}
	if target := filled(sent.TargetID); target != nil {
		id, valid := clock.ParseID(*target)
		if !valid {
			return nil, fault.Field(invalidRequest, "target_id", "must be a valid id")
		}
		wanted.TargetID = &id
	}
	var outcome *approvals.Outcome
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		outcome, err = submit(ctx, tx, wanted, httpapi.Trimmed(sent.PolicyKey))
		return err
	})
	if err != nil {
		return nil, err
	}
	answer := &submitted{Outcome: "pending"}
	switch {
	case !outcome.Required:
		answer.Outcome = "not_required"
	case outcome.Approved:
		answer.Outcome = "approved"
	}
	ids := make([]string, len(outcome.Requests))
	for index, one := range outcome.Requests {
		ids[index] = one.ID
	}
	found, err := requestsAmong(ctx, ids)
	if err != nil {
		return nil, err
	}
	answer.Requests, err = show(ctx, found)
	return answer, err
}
