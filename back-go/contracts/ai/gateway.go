package ai

import (
	"context"
	"strings"

	"aphel/change"
	"aphel/module"
)

type Options struct {
	Task        string
	Tier        *Tier
	Record      *change.Ref
	Correlation string
	Agent       string
}

type Outcome struct {
	CallID   string
	Response Response
	Provider string
	Model    string
	CostUSD  *string
}

type Audio struct {
	Content  []byte
	Type     string
	Name     string
	Language string
}

type Transcript struct {
	CallID string
	Text   string
	Model  string
}

type Embeddings struct {
	CallID  string
	Vectors [][]float32
	Model   string
}

type Gateway interface {
	Complete(ctx context.Context, options Options, request Request) (*Outcome, error)
	Embed(ctx context.Context, options Options, texts []string) (*Embeddings, error)
	Transcribe(ctx context.Context, options Options, audio Audio) (*Transcript, error)
	Routed(ctx context.Context, task string) (bool, error)
}

const disabled = "the AI module is not enabled"

func FindGateway(ctx context.Context) (Gateway, error) {
	return module.Require[Gateway](ctx, CodeUnavailable, disabled)
}

type VectorItem struct{ ID, Text string }

type VectorGroup struct {
	Group string
	Items []VectorItem
}

type VectorMatch struct {
	Group string
	ID    string
	Score float32
}

type VectorQuery struct {
	Task       string
	Collection string
	Text       string
	Limit      int
	Groups     []string
	Narrowed   bool
}

type VectorIndex interface {
	Replace(ctx context.Context, task, collection string, group VectorGroup) error
	Remove(ctx context.Context, collection, group string) error
	Nearest(ctx context.Context, query VectorQuery) ([]VectorMatch, error)
}

func FindVectors(ctx context.Context) (VectorIndex, error) {
	return module.Require[VectorIndex](ctx, CodeUnavailable, disabled)
}

type VectorSource struct {
	Collection string
	Task       string
	Groups     func(ctx context.Context) ([]VectorGroup, error)
}

func SpokenLanguage(locale string) string {
	code, _, _ := strings.Cut(strings.ReplaceAll(locale, "_", "-"), "-")
	if code = strings.ToLower(strings.TrimSpace(code)); len(code) != 2 || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz") != "" {
		return ""
	}
	return code
}
