package system

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"

	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/tenant"
	"aphel/version"
)

type Responses [5]atomic.Uint64

func (r *Responses) Count(status int) {
	if class := status/100 - 1; class >= 0 && class < len(r) {
		r[class].Add(1)
	}
}

type sample struct {
	labels string
	value  int64
}

type exposition struct{ strings.Builder }

func (e *exposition) family(name, kind, help string, samples ...sample) {
	fmt.Fprintf(e, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	for _, one := range samples {
		fmt.Fprintf(e, "%s%s %d\n", name, one.labels, max(one.value, 0))
	}
}

func labels(pairs ...string) string {
	written := make([]string, 0, len(pairs)/2)
	for index := 0; index < len(pairs); index += 2 {
		value := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(pairs[index+1])
		written = append(written, pairs[index]+`="`+value+`"`)
	}
	return "{" + strings.Join(written, ",") + "}"
}

func (r *Responses) Expose(w http.ResponseWriter, request *http.Request) error {
	settings := FromEnvironment()
	if settings.MetricsToken == "" {
		return fault.New(fault.NotFound, "metrics_disabled", "metrics are disabled")
	}
	token, _ := httpapi.BearerToken(request)
	given, expected := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(settings.MetricsToken))
	if subtle.ConstantTimeCompare(given[:], expected[:]) == 0 {
		return fault.New(fault.Unauthorized, "metrics_unauthorized", "a valid metrics token is required")
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, err := io.WriteString(w, r.render(request.Context(), settings))
	return err
}

type measured struct {
	up               bool
	jobs             []KindCounts
	oldest           int64
	overdue          *int64
	alive            int64
	latestWorkerBeat *int64
}

func measure(ctx context.Context, settings Settings) (found measured) {
	db, err := tenant.DB(ctx)
	if err != nil || ping(ctx, db) != nil {
		return found
	}
	now := clock.Now()
	found.up = true
	found.jobs, _ = jobCounts(ctx, db, now)
	if oldest, err := oldestReadyJob(ctx, db, now); err == nil && oldest != nil {
		found.oldest = Age(now, *oldest)
	}
	if next, err := OldestSchedule(ctx, db); err == nil && next != nil {
		late := Age(now, *next)
		found.overdue = &late
	}
	beats, _ := Heartbeats(ctx, db)
	for _, beat := range beats {
		if beat.Role != WorkerRole {
			continue
		}
		silence := Age(now, beat.seen)
		if silence <= int64(settings.WorkerSilence.Seconds()) {
			found.alive++
		}
		if found.latestWorkerBeat == nil || silence < *found.latestWorkerBeat {
			found.latestWorkerBeat = &silence
		}
	}
	return found
}

func (r *Responses) render(ctx context.Context, settings Settings) string {
	found := measure(ctx, settings)
	var up int64
	if found.up {
		up = 1
	}
	var output exposition
	output.family("aphel_build_info", "gauge", "Aphel build information.", sample{labels("version", version.Current), 1})
	output.family("aphel_database_up", "gauge", "Whether the database answered the last probe.", sample{"", up})
	output.family("aphel_jobs", "gauge", "Background jobs by queue and state.", queueSamples(found.jobs)...)
	output.family("aphel_jobs_failed_by_kind", "gauge", "Jobs that exhausted their attempts, by kind.", failedSamples(found.jobs)...)
	output.family("aphel_jobs_oldest_ready_age_seconds", "gauge", "Age of the oldest job ready to run (0 when the queue is empty).", sample{"", found.oldest})
	if found.overdue != nil {
		output.family("aphel_scheduler_overdue_seconds", "gauge", "How late the most overdue recurring schedule is.", sample{"", *found.overdue})
	}
	output.family("aphel_workers_alive", "gauge", "Workers with a recent heartbeat.", sample{"", found.alive})
	if found.latestWorkerBeat != nil {
		output.family("aphel_worker_heartbeat_age_seconds", "gauge", "Seconds since the most recent worker heartbeat.", sample{"", *found.latestWorkerBeat})
	}
	var answered []sample
	for class := range r {
		answered = append(answered, sample{labels("class", fmt.Sprintf("%dxx", class+1)), int64(r[class].Load())})
	}
	output.family("aphel_http_responses_total", "counter", "HTTP responses served by this process, by status class.", answered...)
	return output.String()
}

func queueSamples(jobs []KindCounts) []sample {
	var samples []sample
	for _, one := range byQueue(jobs) {
		for _, state := range []struct {
			name  string
			count int64
		}{{"ready", one.Pending}, {"scheduled", one.Scheduled}, {"running", one.Running}, {"failed", one.Failed}} {
			samples = append(samples, sample{labels("queue", one.Queue, "state", state.name), state.count})
		}
	}
	return samples
}

func failedSamples(jobs []KindCounts) []sample {
	failed := map[string]int64{}
	for _, one := range jobs {
		if one.Failed > 0 {
			failed[one.Kind] += one.Failed
		}
	}
	var samples []sample
	for _, kind := range slices.SortedFunc(maps.Keys(failed), cmp.Compare[string]) {
		samples = append(samples, sample{labels("kind", kind), failed[kind]})
	}
	return samples
}
