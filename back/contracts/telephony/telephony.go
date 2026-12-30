package telephony

import (
	"context"
	"time"

	"aphel/change"
	"aphel/module"
)

const (
	CallLogged      = "call.logged"
	CallUpdated     = "call.updated"
	CallTranscribed = "call.transcribed"
)

var Contract = module.Contract{Name: "telephony", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "telephony.providers", Kind: module.ExtensionPointKey, Description: "Telephony providers"},
}}

type StartRequest struct {
	UserID string
	To     string
	Record *change.Ref
}

type RecordingRequest struct {
	UserID string
	CallID string
}

type Recording struct {
	URL       string
	ExpiresAt *time.Time
}

type Provider struct {
	Key       string
	Module    string
	Label     string
	Start     func(ctx context.Context, request StartRequest) (callID string, err error)
	Recording func(ctx context.Context, request RecordingRequest) (*Recording, error)
}

type Providers func(ctx context.Context) ([]*Provider, error)
