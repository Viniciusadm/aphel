package agents

import (
	"context"
	"time"

	"aphel/change"
	"aphel/record"
)

const (
	Key                = "ai_agents"
	ActorKind          = "ai_agent"
	StartRequested     = "ai_agents.start_requested"
	ResumeRequested    = "ai_agents.resume_requested"
	ConversationRecord = "messaging.conversation"
)

type Mode string

const (
	Manual     Mode = "manual"
	Assisted   Mode = "assisted"
	Autonomous Mode = "autonomous"
)

func (Mode) Choices() []string { return []string{"manual", "assisted", "autonomous"} }

type ModeSource struct {
	Type   string
	Mode   func(ctx context.Context, values record.Values) (Mode, error)
	Origin func(ctx context.Context, values record.Values) (string, error)
}

type Behalf struct {
	Party        change.Ref
	Conversation string
}

type behalfKey struct{}

func OnBehalfOf(ctx context.Context, behalf Behalf) context.Context {
	return context.WithValue(ctx, behalfKey{}, behalf)
}

func CurrentBehalf(ctx context.Context) (Behalf, bool) {
	behalf, acting := ctx.Value(behalfKey{}).(Behalf)
	return behalf, acting
}

type subjectKey struct{}

func WorkingOn(ctx context.Context, record change.Ref) context.Context {
	return context.WithValue(ctx, subjectKey{}, record)
}

func CurrentSubject(ctx context.Context) (change.Ref, bool) {
	subject, working := ctx.Value(subjectKey{}).(change.Ref)
	return subject, working
}

type Outcome string

const (
	Continue Outcome = "continue"
	Resolved Outcome = "resolved"
	Handoff  Outcome = "handoff"
)

func (Outcome) Choices() []string { return []string{"continue", "resolved", "handoff"} }

type Line struct {
	Inbound  bool
	Body     string
	OptionID *string
	At       time.Time
}

type Question struct {
	AgentID      string
	Conversation string
	Party        *change.Ref
	Transcript   []Line
	Goal         string
}

type Reply struct {
	RunID   string
	Text    string
	Outcome Outcome
	Summary string
}

type Agent struct{ ID, Name string }

type Conversations interface {
	Agents(ctx context.Context) ([]Agent, error)
	Converse(ctx context.Context, question Question) (*Reply, error)
}
