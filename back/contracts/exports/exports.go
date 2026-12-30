package exports

import (
	"context"

	"aphel/clock"
	"aphel/module"
	"aphel/query"
)

const (
	Key                = "exports"
	Exportable         = "exports.exportable"
	ReadyNotification  = "export_ready"
	FailedNotification = "export_failed"
)

var Contract = module.Contract{Name: "exports", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "exports.request", Kind: module.ExtensionPointKey, Description: "Scoped queued record exports"},
}}

type Format string

const (
	CSV  Format = "csv"
	XLSX Format = "xlsx"
)

func (Format) Choices() []string { return []string{string(CSV), string(XLSX)} }

func (f Format) MIME() string {
	if f == CSV {
		return "text/csv"
	}
	return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
}

type Query struct {
	Filter   *query.Filter  `json:"filter,omitempty"`
	Sort     []query.Sort   `json:"sort,default"`
	Search   *string        `json:"search,omitempty"`
	Archived query.Archived `json:"archived,default"`
}

type Request struct {
	RecordType string
	Format     Format
	Query      Query
	Columns    []string
	IP         *string
}

type Job struct {
	ID            string        `json:"id"`
	RecordType    string        `json:"record_type"`
	Format        Format        `json:"format"`
	Status        string        `json:"status"`
	Columns       []string      `json:"columns"`
	FileID        *string       `json:"file_id"`
	RowCount      *int64        `json:"row_count"`
	FailureReason *string       `json:"failure_reason"`
	RequestedBy   string        `json:"requested_by"`
	CreatedAt     clock.Moment  `json:"created_at"`
	UpdatedAt     clock.Moment  `json:"updated_at"`
	FinishedAt    *clock.Moment `json:"finished_at"`
}

type Requester interface {
	Request(ctx context.Context, wanted Request) (*Job, error)
}

func RequesterOf(ctx context.Context) (Requester, error) {
	return module.Require[Requester](ctx, "exports_unavailable", "record exports are not enabled")
}
