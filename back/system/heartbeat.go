package system

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
	"aphel/version"
)

const (
	keptHeartbeats  = 24 * time.Hour
	longestHostname = 255
)

type Heartbeat struct {
	Instance string  `json:"instance_id"`
	Role     string  `json:"role"`
	Hostname *string `json:"hostname"`
	Version  string  `json:"version"`
	Started  string  `json:"started_at"`
	LastSeen string  `json:"last_seen_at"`

	started, seen time.Time
}

func (h Heartbeat) SeenAt() time.Time { return h.seen }

func (h Heartbeat) StartedAt() time.Time { return h.started }

func Heartbeats(ctx context.Context, db *database.DB) ([]Heartbeat, error) {
	return database.All(ctx, db, func(row database.Row) (found Heartbeat, err error) {
		err = row.Scan(&found.Instance, &found.Role, &found.Hostname, &found.Version, &found.started, &found.seen)
		found.Started, found.LastSeen = precise(found.started), precise(found.seen)
		return found, err
	}, "SELECT instance_id, role, hostname, version, started_at, last_seen_at FROM system_heartbeats ORDER BY last_seen_at DESC LIMIT 100")
}

func Beat(ctx context.Context, worker string) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return
	}
	warn := func(problem string, err error) {
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, problem, "error", err)
		}
	}
	started, interval := clock.Now(), FromEnvironment().Heartbeat
	_, err = database.Exec(ctx, db, "DELETE FROM system_heartbeats WHERE last_seen_at < ?", started.Add(-keptHeartbeats))
	warn("could not prune old worker heartbeats", err)
	next := time.NewTicker(interval)
	defer next.Stop()
	for ctx.Err() == nil {
		_, err := database.Exec(ctx, db, "INSERT INTO system_heartbeats (instance_id, role, hostname, version, started_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?) AS incoming "+
			"ON DUPLICATE KEY UPDATE last_seen_at = incoming.last_seen_at, version = incoming.version",
			worker, WorkerRole, Hostname(), version.Current, started, clock.Now())
		warn("could not record the worker heartbeat", err)
		select {
		case <-ctx.Done():
		case <-next.C:
		}
	}
	if _, err := database.Exec(context.WithoutCancel(ctx), db, "DELETE FROM system_heartbeats WHERE instance_id = ?", worker); err != nil {
		slog.WarnContext(ctx, "could not remove the worker heartbeat", "error", err)
	}
}

func Hostname() *string {
	name, found := os.LookupEnv("HOSTNAME")
	if !found {
		name, found = os.LookupEnv("COMPUTERNAME")
	}
	for _, path := range []string{"/proc/sys/kernel/hostname", "/etc/hostname"} {
		if found {
			break
		}
		content, err := os.ReadFile(path)
		name, found = string(content), err == nil
	}
	characters := []rune(strings.TrimSpace(name))
	if len(characters) == 0 {
		return nil
	}
	name = string(characters[:min(len(characters), longestHostname)])
	return &name
}
