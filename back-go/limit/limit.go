package limit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"math"
	"sync/atomic"
	"time"

	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

const (
	cleanupEvery = 512
	cleanupBatch = 1000
)

type Limiter struct {
	Scope  string
	Limit  int
	Window time.Duration
}

type Decision struct {
	Allowed   bool
	Limit     int
	Remaining int
	Reset     time.Duration
}

func (d Decision) Rejection(message string) error { return fault.Limited(message, d.Reset, &d.Limit) }

func (l Limiter) Check(ctx context.Context, key, message string) error {
	decision, err := l.Hit(ctx, key)
	if err != nil {
		return err
	}
	if !decision.Allowed {
		return decision.Rejection(message)
	}
	return nil
}

func (l Limiter) Hit(ctx context.Context, key string) (Decision, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return Decision{}, err
	}
	digest := sha256.Sum256([]byte(l.Scope + "\x1f" + key))
	bucket := hex.EncodeToString(digest[:])
	window, now := l.Window.Milliseconds(), time.Now()
	start := now.UnixMilli() - now.UnixMilli()%window
	expires := time.UnixMilli(start + 2*window).UTC()
	_, err = database.Exec(ctx, db,
		"INSERT INTO rate_limit_counters (bucket, window_start, hits, expires_at) VALUES (?, ?, 1, ?) ON DUPLICATE KEY UPDATE hits = hits + 1",
		bucket, start, expires)
	if err != nil {
		return Decision{}, err
	}
	hits, err := database.All(ctx, db, func(row database.Row) (hit [2]int64, err error) {
		return hit, row.Scan(&hit[0], &hit[1])
	}, "SELECT window_start, hits FROM rate_limit_counters WHERE bucket = ? AND window_start IN (?, ?)", bucket, start, start-window)
	if err != nil {
		return Decision{}, err
	}
	count := counter{elapsed: float64(now.UnixMilli() - start), window: float64(window)}
	for _, hit := range hits {
		if hit[0] == start {
			count.current = float64(hit[1])
		} else {
			count.previous = float64(hit[1])
		}
	}
	decision, refused := l.decide(count)
	if refused {
		_, err = database.Exec(ctx, db,
			"UPDATE rate_limit_counters SET hits = hits - 1 WHERE bucket = ? AND window_start = ? AND hits > 0", bucket, start)
	}
	cleanup(ctx, db, now)
	return decision, err
}

func (l Limiter) decide(count counter) (Decision, bool) {
	limit := float64(l.Limit)
	allowed := count.estimate()-1 < limit
	threshold := limit - 1
	if !allowed {
		count.current = max(count.current-1, 0)
	}
	estimate := count.estimate()
	if allowed {
		threshold = max(estimate-1, 0)
	}
	return Decision{
		Allowed:   allowed,
		Limit:     l.Limit,
		Remaining: int(min(max(math.Floor(limit-estimate), 0), limit)),
		Reset:     time.Duration(math.Ceil(count.wait(threshold))) * time.Millisecond,
	}, !allowed
}

type counter struct{ previous, current, elapsed, window float64 }

func (c counter) estimate() float64 {
	return c.previous*(c.window-c.elapsed)/c.window + c.current
}

func (c counter) wait(threshold float64) float64 {
	if c.estimate() <= threshold {
		return 0
	}
	rest := c.window - c.elapsed
	if c.current <= threshold && c.previous > 0 {
		return min(max(rest-(threshold-c.current)*c.window/c.previous, 0), rest)
	}
	if c.current <= threshold {
		return rest
	}
	return rest + c.window*(1-max(threshold, 0)/c.current)
}

var hitsSeen atomic.Uint64

func cleanup(ctx context.Context, db *database.DB, now time.Time) {
	if (hitsSeen.Add(1)-1)%cleanupEvery != 0 {
		return
	}
	if _, err := database.Exec(ctx, db, "DELETE FROM rate_limit_counters WHERE expires_at < ? LIMIT ?", now.UTC(), cleanupBatch); err != nil {
		slog.DebugContext(ctx, "could not clean expired rate limit counters", "error", err)
	}
}
