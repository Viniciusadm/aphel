package sla

import (
	"context"
	"slices"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/record"
)

const (
	Key           = "sla"
	FirstResponse = "first_response"
	Resolution    = "resolution"
	Warned        = "sla.warning"
	Broken        = "sla.breached"

	Normal   = "normal"
	Warning  = "warning"
	Critical = "critical"
	Breached = "breached"
)

var (
	Metrics = []string{FirstResponse, Resolution}
	levels  = []string{Normal, Warning, Critical, Breached}
)

func Rank(level string) int { return max(slices.Index(levels, level), 0) }

type Milestones interface {
	Reach(ctx context.Context, tx *database.Tx, record change.Ref, metric string) error
}

type Exemption func(kind string, values record.Values, metric string) bool

type Clock struct {
	RecordID string
	Metric   string
	DueAt    time.Time
	Level    string
	Paused   bool
}

type Reader interface {
	Running(ctx context.Context, kind string, limit int) ([]Clock, error)
}
