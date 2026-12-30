package leads

import (
	"context"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
)

const (
	Key                 = "leads"
	LifecycleStageField = "lifecycle_stage"
	LeadStage           = "lead"
)

var Contract = module.Contract{Name: "leads", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: Qualifying.Key, Kind: module.VetoHookKey, Description: "Before lead qualification"},
	{Key: Converting.Key, Kind: module.FilterHookKey, Description: "Enrich owner-managed lead conversion values"},
	{Key: "leads.converter", Kind: module.ExtensionPointKey, Description: "Transactional lead conversion and pending commits"},
}}

type Lead struct {
	ID        string
	Values    map[string]any
	UpdatedAt time.Time
}

func FromRecord(values map[string]any) (*Lead, error) {
	id, _ := values["id"].(string)
	if id == "" {
		return nil, fault.New(fault.Internal, "", "the lead has no identity")
	}
	written, _ := values["updated_at"].(string)
	updated, problem := payload.ParseMoment(written)
	if problem != "" {
		return nil, fault.New(fault.Forbidden, "", "the lead record version is not readable")
	}
	return &Lead{ID: id, Values: values, UpdatedAt: updated}, nil
}

func (l *Lead) CompanyID() string {
	id, _ := l.Values["company_id"].(string)
	return id
}

type Conversion struct {
	Lead    *Lead
	Deal    map[string]any
	Company map[string]any
}

var (
	Qualifying = &module.Hook[Lead]{Key: "leads.qualifying", Kind: module.Veto, Description: "Before lead qualification"}
	Converting = &module.Hook[Conversion]{Key: "leads.converting", Kind: module.Filter, Description: "Enrich owner-managed lead conversion values"}
)

type ConvertRequest struct {
	PipelineID string
	StageID    *string
	Title      *string
	Amount     *string
	Currency   *string
}

type Converted struct {
	DealID    string
	CompanyID *string
}

type Converter interface {
	Convert(ctx context.Context, tx *database.Tx, lead *Lead, request ConvertRequest) (*Converted, error)
}

type MergeHistory interface {
	Stage(ctx context.Context, tx *database.Tx, recordType, id string) (stage *string, found bool, err error)
	Changed(ctx context.Context, tx *database.Tx, subject change.Ref, before, after *string) error
}
