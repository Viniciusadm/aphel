package approvals

import (
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/query"
)

const (
	policyType = "approvals.approval_policy"

	policyCreated     = "approval_policy.created"
	policyUpdated     = "approval_policy.updated"
	policyDeleted     = "approval_policy.deleted"
	policiesReordered = "approval_policy.reordered"

	codePolicyMissing = "approval_policy_not_found"
	codeKeyTaken      = "approval_policy_key_taken"

	invalidPolicy = "invalid approval policy"
	stageField    = "stage_id"
	noRecord      = "00000000-0000-0000-0000-000000000000"

	policyDeletedReason = "policy_deleted"
	policyChangedReason = "policy_changed"

	mostSteps          = 10
	longestName        = 140
	longestDescription = 2_000
	longestFormula     = 2_000
	mostLocked         = 100
	mostHours          = 24 * 90
)

type conditionKind string

const (
	always    conditionKind = "always"
	byFilter  conditionKind = "filter"
	byFormula conditionKind = "formula"
)

func (conditionKind) Choices() []string { return []string{"always", "filter", "formula"} }

type approverKind string

const (
	oneUser      approverKind = "user"
	aRole        approverKind = "role"
	ownerManager approverKind = "owner_team_manager"
)

func (approverKind) Choices() []string { return []string{"user", "role", "owner_team_manager"} }

type rule string

const (
	anyone   rule = "any"
	everyone rule = "all"
)

func (rule) Choices() []string { return []string{"any", "all"} }

func (r rule) satisfied(approvals, approvers int) bool {
	if r == everyone {
		return approvers > 0 && approvals >= approvers
	}
	return approvals >= 1
}

type step struct {
	ID       string       `db:"id,key" json:"id"`
	PolicyID string       `db:"policy_id" json:"-"`
	Position int          `db:"position" json:"position"`
	Name     *string      `db:"name" json:"name"`
	Kind     approverKind `db:"approver_kind" json:"approver_kind"`
	UserID   *string      `db:"approver_user_id" json:"approver_user_id"`
	RoleID   *string      `db:"approver_role_id" json:"approver_role_id"`
	Rule     rule         `db:"rule" json:"rule"`
}

type policy struct {
	ID            string           `db:"id,key" json:"id"`
	Key           string           `db:"key,fixed" json:"key"`
	Name          string           `db:"name" json:"name"`
	Description   *string          `db:"description" json:"description"`
	RecordType    string           `db:"record_type" json:"record_type"`
	Moment        approvals.Moment `db:"moment" json:"moment"`
	TargetID      *string          `db:"target_id" json:"target_id"`
	Version       int              `db:"version" json:"-"`
	ConditionKind conditionKind    `db:"condition_kind" json:"condition_kind"`
	Filter        *query.Filter    `db:"condition_filter" json:"condition_filter"`
	Formula       *string          `db:"condition_formula" json:"condition_formula"`
	Locked        []string         `db:"locked_fields" json:"locked_fields"`
	DueHours      *int64           `db:"due_hours" json:"due_hours"`
	Active        bool             `db:"is_active" json:"is_active"`
	Position      int              `db:"position" json:"position"`
	Steps         []step           `json:"steps"`
	CreatedBy     *string          `db:"created_by,fixed" json:"created_by"`
	CreatedAt     clock.Moment     `db:"created_at,fixed" json:"created_at"`
	UpdatedAt     clock.Moment     `db:"updated_at" json:"updated_at"`
}

type sentStep struct {
	_      payload.Strict
	Name   *string      `json:"name"`
	Kind   approverKind `json:"approver_kind"`
	UserID *string      `json:"approver_user_id"`
	RoleID *string      `json:"approver_role_id"`
	Rule   *rule        `json:"rule"`
}

type sentPolicy struct {
	_             payload.Strict
	Key           *string                  `json:"key"`
	Name          *string                  `json:"name"`
	Description   payload.Optional[string] `json:"description"`
	RecordType    *string                  `json:"record_type"`
	Moment        *string                  `json:"moment"`
	TargetID      payload.Optional[string] `json:"target_id"`
	ConditionKind *conditionKind           `json:"condition_kind"`
	Filter        any                      `json:"condition_filter,default"`
	Formula       payload.Optional[string] `json:"condition_formula"`
	Locked        *[]string                `json:"locked_fields"`
	DueHours      payload.Optional[int64]  `json:"due_hours"`
	Active        *bool                    `json:"is_active"`
	Steps         *[]sentStep              `json:"steps"`
}

type draft struct {
	key, name, recordType, moment string
	description, target, formula  *string
	condition                     conditionKind
	filter                        any
	locked                        []string
	dueHours                      *int64
	active                        bool
	steps                         []sentStep
}

func set[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

func (d *draft) apply(sent *sentPolicy) {
	set(&d.name, sent.Name)
	set(&d.recordType, sent.RecordType)
	set(&d.moment, sent.Moment)
	set(&d.condition, sent.ConditionKind)
	set(&d.locked, sent.Locked)
	set(&d.active, sent.Active)
	set(&d.steps, sent.Steps)
	if sent.Description.Set {
		d.description = sent.Description.Value
	}
	if sent.TargetID.Set {
		d.target = sent.TargetID.Value
	}
	if sent.Formula.Set {
		d.formula = sent.Formula.Value
	}
	if sent.DueHours.Set {
		d.dueHours = sent.DueHours.Value
	}
	if sent.Filter != nil {
		d.filter = sent.Filter
	}
}

func (p *policy) draft() *draft {
	written := &draft{
		key: p.Key, name: p.Name, recordType: p.RecordType, moment: string(p.Moment), description: p.Description, target: p.TargetID, formula: p.Formula,
		condition: p.ConditionKind, locked: p.Locked, dueHours: p.DueHours, active: p.Active,
	}
	if p.Filter != nil {
		written.filter = p.Filter
	}
	for _, known := range p.Steps {
		written.steps = append(written.steps, sentStep{Name: known.Name, Kind: known.Kind, UserID: known.UserID, RoleID: known.RoleID, Rule: &known.Rule})
	}
	return written
}

func (p *policy) ref() *change.Ref { return &change.Ref{Type: policyType, ID: p.ID} }

func (p *policy) taken() []snapshot {
	taken := make([]snapshot, len(p.Steps))
	for index, known := range p.Steps {
		taken[index] = snapshot{Position: known.Position, Name: known.Name, Kind: known.Kind, UserID: known.UserID, RoleID: known.RoleID, Rule: known.Rule}
	}
	return taken
}

func (p *policy) summary() map[string]any {
	return map[string]any{
		"key": p.Key, "name": p.Name, "description": p.Description, "record_type": p.RecordType, "moment": p.Moment, "target_id": p.TargetID,
		"condition_kind": p.ConditionKind, "condition_filter": p.Filter, "condition_formula": p.Formula, "locked_fields": p.Locked,
		"due_hours": p.DueHours, "is_active": p.Active, "steps": p.taken(),
	}
}

func missingPolicy() error {
	return fault.New(fault.NotFound, codePolicyMissing, "approval policy was not found")
}

func filled(value *string) *string {
	written := httpapi.Trimmed(value)
	if written == "" {
		return nil
	}
	return &written
}
