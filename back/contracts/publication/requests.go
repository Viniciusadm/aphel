package publication

import (
	"slices"
	"time"

	"aphel/clock"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

type Action string

const (
	Activate Action = "activate"
	Withdraw Action = "withdraw"
)

type RequestStatus string

const (
	AwaitingApproval RequestStatus = "awaiting_approval"
	Scheduled        RequestStatus = "scheduled"
	Ready            RequestStatus = "ready"
	Completed        RequestStatus = "completed"
	Superseded       RequestStatus = "superseded"
	Cancelled        RequestStatus = "cancelled"
	Blocked          RequestStatus = "blocked"
	Failed           RequestStatus = "failed"
)

var OpenStatuses = []string{string(AwaitingApproval), string(Scheduled), string(Ready)}

func (s RequestStatus) Open() bool { return slices.Contains(OpenStatuses, string(s)) }

type Revision struct {
	ID           string      `json:"id"`
	RecordType   string      `json:"record_type"`
	RecordID     string      `json:"record_id"`
	Number       int         `json:"number"`
	Format       int         `json:"format"`
	Payload      any         `json:"payload"`
	PayloadHash  string      `json:"payload_hash"`
	DraftVersion clock.Exact `json:"draft_version"`
	Note         *string     `json:"note"`
	Title        *string     `json:"title"`
	CreatedBy    *string     `json:"created_by"`
	CreatedAt    clock.Exact `json:"created_at"`
}

type Request struct {
	ID          string        `json:"id"`
	RecordType  string        `json:"record_type"`
	RecordID    string        `json:"record_id"`
	Action      Action        `json:"action"`
	RevisionID  *string       `json:"revision_id"`
	Generation  uint64        `json:"generation"`
	Status      RequestStatus `json:"status"`
	RunAt       *clock.Exact  `json:"run_at"`
	RequestedBy *string       `json:"requested_by"`
	ReasonCode  *string       `json:"reason_code"`
	CreatedAt   clock.Exact   `json:"created_at"`
	CompletedAt *clock.Exact  `json:"completed_at"`
}

type Status struct {
	RecordType       string       `json:"record_type"`
	RecordID         string       `json:"record_id"`
	Generation       uint64       `json:"generation"`
	FirstPublishedAt *clock.Exact `json:"first_published_at"`
	Active           *Revision    `json:"active_revision"`
	Requests         []Request    `json:"requests"`
}

type RevisionPage struct {
	Data  []Revision `json:"data"`
	Total int        `json:"total"`
}

type CaptureInput struct {
	_               payload.Strict
	RecordType      string     `json:"record_type"`
	RecordID        string     `json:"record_id"`
	ExpectedVersion *time.Time `json:"expected_version"`
	Note            *string    `json:"note"`
}

type RequestInput struct {
	_          payload.Strict
	RevisionID string     `json:"revision_id"`
	At         *time.Time `json:"at"`
	Key        string     `json:"idempotency_key"`
}

type WithdrawInput struct {
	_          payload.Strict
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
	Key        string `json:"idempotency_key"`
}

type IDInput struct {
	_  payload.Strict
	ID string `json:"id"`
}

type RestoreInput struct {
	_               payload.Strict
	RevisionID      string     `json:"revision_id"`
	ExpectedVersion *time.Time `json:"expected_version"`
}

type RecordInput struct {
	_          payload.Strict
	RecordType string  `json:"record_type"`
	RecordID   string  `json:"record_id"`
	Page       *uint32 `json:"page"`
	PerPage    *uint32 `json:"per_page"`
}

var (
	CaptureDraft     = module.Operation[CaptureInput, *Revision]{Key: OpCapture}
	RequestPublish   = module.Operation[RequestInput, *Request]{Key: OpRequest}
	WithdrawActive   = module.Operation[WithdrawInput, *Request]{Key: OpWithdraw}
	CancelRequest    = module.Operation[IDInput, *Request]{Key: OpCancel}
	RetryRequest     = module.Operation[IDInput, *Request]{Key: OpRetry}
	RestoreDraft     = module.Operation[RestoreInput, record.Values]{Key: OpRestore}
	ReadStatus       = module.Operation[RecordInput, *Status]{Key: OpStatus}
	ListOfRevisions  = module.Operation[RecordInput, *RevisionPage]{Key: OpRevisions}
	RevisionContents = module.Operation[IDInput, *Revision]{Key: OpRevision}
)
