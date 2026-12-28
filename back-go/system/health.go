package system

import (
	"context"
	"net/http"
	"strings"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/httpapi"
	"aphel/organization"
	"aphel/tenant"
)

const (
	healthy = "ok"
	failing = "fail"
	skipped = "skipped"

	WorkerRole = "worker"
)

type Check struct {
	Name      string  `json:"name"`
	Status    string  `json:"status"`
	Reason    *string `json:"reason"`
	Age       *int64  `json:"age_seconds"`
	Threshold *uint64 `json:"threshold_seconds"`
}

type Readiness struct {
	Status    string  `json:"status"`
	Checks    []Check `json:"checks"`
	CheckedAt string  `json:"checked_at"`
}

func (r *Readiness) Ready() bool { return r.Status == healthy }

func precise(moment time.Time) string { return moment.UTC().Format("2006-01-02T15:04:05.000Z") }

func preciseOrNull(moment *time.Time) *string {
	if moment == nil {
		return nil
	}
	written := precise(*moment)
	return &written
}

func Age(now, then time.Time) int64 { return max(int64(now.Sub(then)/time.Second), 0) }

func judged(name string, passes bool, reason string) Check {
	if passes {
		return Check{Name: name, Status: healthy}
	}
	return Check{Name: name, Status: failing, Reason: &reason}
}

func (c Check) aged(seconds *int64, most time.Duration) Check {
	threshold := uint64(most / time.Second)
	c.Age, c.Threshold = seconds, &threshold
	return c
}

func stale(name string, seconds int64, most time.Duration, reason string) Check {
	return judged(name, seconds <= int64(most/time.Second), reason).aged(&seconds, most)
}

func CheckReadiness(ctx context.Context) *Readiness {
	settings, now := FromEnvironment(), clock.Now()
	db, err := tenant.DB(ctx)
	if err == nil {
		err = ping(ctx, db)
	}
	reachable := err == nil
	checks := []Check{judged("database", reachable, "unreachable"), judged("storage", ProbeStorage(ctx) == nil, "unavailable")}
	if reachable {
		checks = append(checks, settings.worker(ctx, db, now), settings.scheduler(ctx, db, now), settings.queue(ctx, db, now))
	} else {
		for _, name := range []string{"worker", "scheduler", "queue"} {
			checks = append(checks, judged(name, false, "database_unreachable"))
		}
	}
	found := &Readiness{Status: healthy, Checks: checks, CheckedAt: precise(now)}
	for _, check := range checks {
		if check.Status == failing {
			found.Status = failing
		}
	}
	return found
}

func ProbeStorage(ctx context.Context) error {
	storage, err := organization.Storage(ctx)
	if err != nil {
		return err
	}
	key := "system/health/probe-" + strings.ReplaceAll(clock.NewID(), "-", "")
	if err := storage.Put(ctx, key, strings.NewReader(healthy), int64(len(healthy))); err != nil {
		return err
	}
	return storage.Delete(ctx, key)
}

func (s Settings) worker(ctx context.Context, db *database.DB, now time.Time) Check {
	if !s.RequireWorker {
		return disabled("worker")
	}
	seen, err := LastBeat(ctx, db, nil)
	switch {
	case err != nil:
		return judged("worker", false, "query_failed")
	case seen == nil:
		return judged("worker", false, "no_heartbeat").aged(nil, s.WorkerSilence)
	}
	return stale("worker", Age(now, *seen), s.WorkerSilence, "heartbeat_stale")
}

func (s Settings) scheduler(ctx context.Context, db *database.DB, now time.Time) Check {
	if !s.RequireWorker {
		return disabled("scheduler")
	}
	next, err := OldestSchedule(ctx, db)
	switch {
	case err != nil:
		return judged("scheduler", false, "query_failed")
	case next == nil:
		return judged("scheduler", false, "never_started").aged(nil, s.SchedulerDelay)
	}
	return stale("scheduler", Age(now, *next), s.SchedulerDelay, "schedules_overdue")
}

func (s Settings) queue(ctx context.Context, db *database.DB, now time.Time) Check {
	oldest, err := oldestReadyJob(ctx, db, now)
	if err != nil {
		return judged("queue", false, "query_failed")
	}
	if oldest == nil {
		oldest = &now
	}
	return stale("queue", Age(now, *oldest), s.QueueDelay, "backlog_delayed")
}

func disabled(name string) Check {
	reason := "disabled"
	return Check{Name: name, Status: skipped, Reason: &reason}
}

func Ready(w http.ResponseWriter, r *http.Request) error {
	found, status := CheckReadiness(r.Context()), http.StatusOK
	if !found.Ready() {
		status = http.StatusServiceUnavailable
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpapi.JSON(w, status, found)
}
