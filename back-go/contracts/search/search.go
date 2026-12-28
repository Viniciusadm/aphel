package search

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/jobs"
)

type Refresh struct {
	Type string
	IDs  []string
}

func Everything() Refresh { return Refresh{} }

type Content struct {
	Key      string
	Read     access.Permission
	Applies  func(ctx context.Context, kind string) (bool, error)
	Load     func(ctx context.Context, kind string, ids []string) (map[string]string, error)
	Listens  []string
	Affected func(ctx context.Context, event change.Event) ([]Refresh, error)
}

type Reindexed struct{ Indexed, Removed int64 }

type Maintenance interface {
	Job() jobs.Job
	Rebuild(ctx context.Context) (Reindexed, error)
}

type Match struct {
	ID    string
	Title string
	Score float64
}

type Finder interface {
	Find(ctx context.Context, kind, words string, limit int) ([]Match, error)
}
