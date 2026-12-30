package portal

import (
	"context"
	"encoding/json"

	"aphel/module"
)

const (
	Key             = "customer_portal"
	SectionPoint    = "customer_portal.section"
	SlotPoint       = "customer_portal.slot"
	AdminRole       = "admin"
	AccessOperation = "customer_portal.access"
)

type Role struct {
	Key   string            `json:"key"`
	Label map[string]string `json:"label"`
}

type Info struct {
	Key    string            `json:"key"`
	Label  map[string]string `json:"label"`
	Roles  []Role            `json:"roles"`
	Island string            `json:"island"`
	Order  int               `json:"order"`
	Icon   *string           `json:"icon"`
}

type Call struct {
	CustomerID string
	PersonID   string
	CompanyID  string
	Role       string
	Method     string
	Path       string
	Query      map[string]string
	Body       json.RawMessage
	IP         *string
}

type File struct {
	Type    string
	Name    string
	Content []byte
}

type Section struct {
	Info   Info
	Handle func(ctx context.Context, call *Call) (any, error)
}

type (
	AccessRequest = json.RawMessage
	AccessAnswer  = any
)

var Access = module.Operation[AccessRequest, AccessAnswer]{Key: AccessOperation}
