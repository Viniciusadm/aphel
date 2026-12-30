package connectors

import (
	"context"

	"aphel/module"
)

const (
	Key            = "connectors"
	IntakePoint    = "connectors.intake"
	SourcePoint    = "connectors.source"
	QueryOperation = "connectors.query"
	ActorKind      = "connector"
)

type IntakeDeclaration struct {
	Label      *string  `json:"label"`
	Extensions []string `json:"extensions,default"`
}

type IntakeFile struct {
	ConnectorID  string `json:"connector_id"`
	FolderID     string `json:"folder_id"`
	FileID       string `json:"file_id"`
	Name         string `json:"name"`
	RelativePath string `json:"relative_path"`
	Checksum     string `json:"checksum"`
	Size         int64  `json:"size"`
}

type Status string

const (
	Accepted Status = "accepted"
	Pending  Status = "pending"
	Rejected Status = "rejected"
)

func (Status) Choices() []string { return []string{"accepted", "pending", "rejected"} }

type Outcome struct {
	Status     Status  `json:"status"`
	Message    *string `json:"message"`
	RecordType *string `json:"record_type"`
	RecordID   *string `json:"record_id"`
	Filing     *Filing `json:"filing"`
}

type Filing struct {
	Name      *string           `json:"name"`
	OwnerType *string           `json:"owner_type"`
	OwnerID   *string           `json:"owner_id"`
	Date      *string           `json:"date"`
	Values    map[string]string `json:"values,default"`
}

type Intake struct {
	Key         string
	Declaration IntakeDeclaration
	Receive     func(ctx context.Context, file *IntakeFile) (*Outcome, error)
}

type SourceDeclaration struct {
	Label   *string            `json:"label"`
	Kind    string             `json:"kind"`
	Queries []QueryDeclaration `json:"queries,default"`
}

type QueryDeclaration struct {
	Key       string   `json:"key"`
	Statement string   `json:"statement"`
	Params    []string `json:"params,default"`
}

type QueryRequest struct {
	Source         string         `json:"source"`
	Query          string         `json:"query"`
	Params         map[string]any `json:"params,default"`
	ConnectorID    *string        `json:"connector_id"`
	TimeoutSeconds *uint32        `json:"timeout_seconds"`
}

type QueryResult struct {
	Rows []map[string]any `json:"rows"`
}

var Query = module.Operation[QueryRequest, *QueryResult]{Key: QueryOperation}
