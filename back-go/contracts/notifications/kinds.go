package notifications

import (
	"context"
	"slices"
	"strings"

	"aphel/module"
)

const (
	KeySource = "notifications.source"
	KeyTexts  = "notifications.texts"

	DailyDigest       = "daily_digest"
	AutomationMessage = "automation_message"
	AutomationEmail   = "automation_email"
	AutomationSkipped = "automation_skipped"
)

var Contract = module.Contract{Name: "notifications", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: KeySource, Kind: module.ExtensionPointKey, Description: "Owner-provided notification intents"},
	{Key: KeyTexts, Kind: module.ExtensionPointKey, Description: "Owner-provided notification presentation"},
}}

type Channel string

const (
	InApp   Channel = "in_app"
	Email   Channel = "email"
	Push    Channel = "push"
	Message Channel = "message"
)

var Channels = []Channel{InApp, Email, Push, Message}

func (Channel) Choices() []string {
	return []string{string(InApp), string(Email), string(Push), string(Message)}
}

type Definition struct {
	Kind           string
	Channels       []Channel
	EmailByDefault bool
	PushByDefault  bool
}

func (d Definition) declared() []Channel {
	if d.Channels == nil {
		return []Channel{InApp, Email, Push}
	}
	return d.Channels
}

func (d Definition) Available() []Channel {
	channels := slices.Clone(d.declared())
	if slices.Contains(channels, InApp) && !slices.Contains(channels, Message) {
		channels = append(channels, Message)
	}
	return channels
}

func (d Definition) Supports(channel Channel) bool { return slices.Contains(d.Available(), channel) }

func (d Definition) Default(channel Channel) bool {
	if !slices.Contains(d.declared(), channel) {
		return false
	}
	switch channel {
	case InApp:
		return true
	case Email:
		return d.EmailByDefault
	case Push:
		return d.PushByDefault
	}
	return false
}

type Definitions func(ctx context.Context) ([]Definition, error)

func Kinds(ctx context.Context) ([]Definition, error) {
	declared, err := module.Extensions[Definition](ctx)
	if err != nil {
		return nil, err
	}
	sources, err := module.Extensions[Definitions](ctx)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		more, err := source(ctx)
		if err != nil {
			return nil, err
		}
		declared = append(declared, more...)
	}
	latest := make(map[string]int, len(declared))
	var kinds []Definition
	for _, definition := range declared {
		if at, repeated := latest[definition.Kind]; repeated {
			kinds[at] = definition
			continue
		}
		latest[definition.Kind] = len(kinds)
		kinds = append(kinds, definition)
	}
	slices.SortFunc(kinds, func(left, right Definition) int { return strings.Compare(left.Kind, right.Kind) })
	return kinds, nil
}

func FindKind(ctx context.Context, kind string) (*Definition, error) {
	kinds, err := Kinds(ctx)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(kinds, func(known Definition) bool { return known.Kind == kind })
	if at < 0 {
		return nil, nil
	}
	return &kinds[at], nil
}
