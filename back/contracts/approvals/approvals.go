package approvals

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/module"
)

type Moment string

const (
	StageChange Moment = "stage_change"
	QuoteSend   Moment = "quote_send"
	OnDemand    Moment = "on_demand"
)

var momentShape = regexp.MustCompile(`^[a-z0-9_.]{1,64}$`)

func ParseMoment(written string) (Moment, bool) {
	written = strings.TrimSpace(written)
	return Moment(written), momentShape.MatchString(written)
}

type MomentTarget string

const (
	NoTarget      MomentTarget = "none"
	PolicyTarget  MomentTarget = "policy"
	SubjectTarget MomentTarget = "subject"
)

type MomentDefinition struct {
	Moment      Moment
	Label       string
	Target      MomentTarget
	RecordTypes []string
}

func (d *MomentDefinition) AppliesTo(recordType string) bool {
	return d.RecordTypes == nil || slices.Contains(d.RecordTypes, recordType)
}

type Status string

const (
	Pending   Status = "pending"
	Approved  Status = "approved"
	Rejected  Status = "rejected"
	Cancelled Status = "cancelled"
)

func (Status) Choices() []string { return []string{"pending", "approved", "rejected", "cancelled"} }

const (
	CodePending    = "approval_pending"
	CodeRequired   = "approval_required"
	EventApproved  = "approval.approved"
	EventRejected  = "approval.rejected"
	EventCancelled = "approval.cancelled"
)

type PolicyTemplate struct {
	Key          string
	Name         string
	Description  *string
	RecordType   string
	Moment       Moment
	Filter       any
	LockedFields []string
	Steps        []StepTemplate
}

type StepTemplate struct {
	Name           *string
	ApproverKind   string
	ApproverUserID *string
	ApproverRoleID *string
	Rule           string
}

var Contract = module.Contract{Name: "approvals", Version: "1.1.0", Keys: []module.ContractKey{
	{Key: "approvals.gate", Kind: module.ExtensionPointKey, Description: "Scoped approval checkpoints and submissions"},
	{Key: "approvals.moments", Kind: module.ExtensionPointKey, Description: "Owner-contributed approval moments and how they target records"},
	{Key: "approvals.defaults", Kind: module.ExtensionPointKey, Description: "Owner-contributed default approval policies"},
}}

type Checkpoint struct {
	Record   change.Ref
	Moment   Moment
	TargetID *string
}

type Submission struct {
	Checkpoint
	Comment *string
}

type Request struct {
	ID           string
	PolicyID     string
	PolicyName   string
	Record       change.Ref
	Moment       Moment
	TargetID     *string
	Status       Status
	CurrentStep  int
	LockedFields []string
	ResolvedAt   *time.Time
}

type Outcome struct {
	Required bool
	Approved bool
	Requests []Request
}

type Gate interface {
	Check(ctx context.Context, tx *database.Tx, checkpoint Checkpoint) error
	Submit(ctx context.Context, tx *database.Tx, submission Submission) (*Outcome, error)
	CancelOpen(ctx context.Context, tx *database.Tx, subject change.Ref, reason string) (int, error)
	RequestsFor(ctx context.Context, subject change.Ref) ([]Request, error)
	RetainedTargets(ctx context.Context, subject change.Ref, moment Moment) ([]string, error)
}

type RequirementSource func(ctx context.Context, recordType string, moment Moment) (bool, error)

func ProviderRequired(ctx context.Context, recordType string, moment Moment) (bool, error) {
	sources, err := module.AllExtensions[RequirementSource](ctx)
	if err != nil {
		return false, err
	}
	for _, configured := range sources {
		if required, err := configured(ctx, recordType, moment); err != nil || required {
			return required, err
		}
	}
	return false, nil
}

type MomentSource func(ctx context.Context) ([]MomentDefinition, error)
