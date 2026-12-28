package system

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Settings struct {
	WorkerSilence  time.Duration
	SchedulerDelay time.Duration
	QueueDelay     time.Duration
	RequireWorker  bool
	Heartbeat      time.Duration
	MetricsToken   string
	FreeDiskMB     uint64
}

func FromEnvironment() Settings {
	required, set := os.LookupEnv("HEALTH_REQUIRE_WORKER")
	return Settings{
		WorkerSilence:  seconds("HEALTH_WORKER_MAX_SILENCE_SECS", 90),
		SchedulerDelay: seconds("HEALTH_SCHEDULER_MAX_DELAY_SECS", 120),
		QueueDelay:     seconds("HEALTH_QUEUE_MAX_DELAY_SECS", 300),
		RequireWorker:  !set || !slices.Contains([]string{"0", "false", "FALSE", "no", "NO"}, strings.TrimSpace(required)),
		Heartbeat:      seconds("WORKER_HEARTBEAT_INTERVAL_SECS", 15),
		MetricsToken:   strings.TrimSpace(os.Getenv("METRICS_TOKEN")),
		FreeDiskMB:     whole("UPGRADE_MIN_FREE_DISK_MB", 500, 0),
	}
}

func seconds(name string, value uint64) time.Duration {
	return time.Duration(whole(name, value, 1)) * time.Second
}

func whole(name string, value, minimum uint64) uint64 {
	parsed, err := strconv.ParseUint(strings.TrimSpace(os.Getenv(name)), 10, 64)
	if err != nil || parsed < minimum {
		return value
	}
	return parsed
}
