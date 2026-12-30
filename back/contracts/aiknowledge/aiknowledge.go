package aiknowledge

import (
	"context"
	"log/slog"
	"time"

	"aphel/change"
	"aphel/contracts/agents"
	"aphel/module"
	"aphel/record"
)

const (
	Rule       = "rule"
	Procedure  = "procedure"
	Service    = "service"
	Example    = "example"
	ScopeAll   = "all"
	ScopeTask  = "task"
	Writing    = "writing"
	ScopeAgent = "agent"

	Article = "knowledge.article"
)

type Target struct{ ID, Label string }

type Scope struct {
	Kind      string
	Label     func(locale string) string
	Reference string
	Targets   func(ctx context.Context) ([]Target, error)
	Of        func(ctx context.Context, kind string, values record.Values) ([]string, error)
}

type Item struct {
	Kind      string
	Origin    string
	ID        string
	Title     string
	Text      string
	Scope     *string
	UpdatedAt *time.Time
	Path      *string
}

type Source struct {
	Items      func(ctx context.Context, limit int) ([]Item, error)
	ForMessage func(ctx context.Context, message string, limit int) ([]Item, error)
}

type Use struct{ Kind, ID, Title string }

type Log interface {
	Used(ctx context.Context, subject change.Ref, task string, uses []Use) error
}

func NoteUse(ctx context.Context, task string, uses []Use) {
	subject, working := agents.CurrentSubject(ctx)
	if !working || len(uses) == 0 {
		return
	}
	log, found, err := module.Provider[Log](ctx)
	if err == nil && found {
		err = log.Used(ctx, subject, task, uses)
	}
	if err != nil {
		slog.WarnContext(ctx, "could not note the knowledge an AI task used", "error", err)
	}
}
