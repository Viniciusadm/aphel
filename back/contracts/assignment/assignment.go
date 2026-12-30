package assignment

import (
	"context"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
)

const (
	Key            = "assignment"
	Manage         = "assignment.manage"
	Rule           = "assignment.rule"
	Workload       = "assignment.workload"
	OpenWhileEmpty = "assignment.workload_open_while_empty"
)

var Contract = module.Contract{Name: "assignment", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: Workload, Kind: module.ExtensionPointKey, Description: "Owner-declared active workload states"},
	{Key: Rule, Kind: module.ReferenceKey, Description: "A record assignment rule"},
}}

type WorkloadMapping struct {
	StateField   string   `json:"state_field"`
	ActiveStates []string `json:"active_states"`
}

func WorkloadOf(entity *record.Entity) (WorkloadMapping, bool) {
	mapping, found := entity.Traits[Workload].(WorkloadMapping)
	return mapping, found
}

func OpenFieldsOf(entity *record.Entity) []string {
	fields, _ := entity.Traits[OpenWhileEmpty].([]string)
	return fields
}

type Creation struct {
	Rule           string
	RecordType     string
	Values         map[string]any
	Body           map[string]any
	OwnerField     string
	Source         string
	IdempotencyKey string
}

type Request struct {
	Rule           string
	Record         change.Ref
	Values         map[string]any
	OwnerField     string
	Source         string
	IdempotencyKey string
	Keep           *string
}

type Option struct {
	ID   string
	Name string
}

type Selector interface {
	Options(ctx context.Context, recordType string) ([]Option, error)
	Usable(ctx context.Context, rule, recordType string) (bool, error)
	Select(ctx context.Context, rule, recordType string, values map[string]any, source, idempotencyKey string) (*string, error)
	Create(ctx context.Context, creation Creation) (*change.Ref, error)
	Assign(ctx context.Context, request Request) (*string, error)
}

func SelectorOf(ctx context.Context) (Selector, error) {
	found, err := module.Extensions[Selector](ctx)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	if len(found) > 1 {
		return nil, fault.New(fault.Configuration, "", "multiple assignment selectors")
	}
	return found[0], nil
}

type HostMember struct {
	UserID    string
	Away      bool
	AwayFrom  *time.Time
	AwayUntil *time.Time
}

type HostRule struct {
	ID      string
	Name    string
	Active  bool
	Members []HostMember
}

type WeightedHost struct {
	UserID string
	Weight int
}

type HostPool struct {
	Rule    *HostRule
	Members []WeightedHost
}

type HostPick struct {
	Tracked bool
	UserID  string
}

type Hosts interface {
	RuleNames(ctx context.Context, ids []string) (map[string]string, error)
	FindRule(ctx context.Context, id string) (*HostRule, error)
	ActiveRules(ctx context.Context) ([]HostRule, error)
	Pool(ctx context.Context, id string, at time.Time) (*HostPool, error)
	Pick(ctx context.Context, tx *database.Tx, id string, hosts []WeightedHost) (HostPick, error)
}
