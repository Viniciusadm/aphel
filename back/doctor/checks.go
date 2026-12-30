package doctor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"aphel/clock"
	"aphel/database"
	"aphel/migrate"
	"aphel/organization"
	"aphel/secrets"
	"aphel/storage"
	"aphel/system"
	"aphel/tenant"
)

type Verdict string

const (
	Fine    Verdict = "ok"
	Warning Verdict = "warning"
	Failed  Verdict = "FAIL"
	Skipped Verdict = "skipped"

	connectTime = 5 * time.Second
	storageTime = 15 * time.Second
	connections = 2
	oldestMySQL = 8
	megabyte    = 1 << 20

	missingTable = 1146

	noTable = "table not available"
)

type Check struct {
	Name    string
	Verdict Verdict
	Detail  string
}

func Connect(ctx context.Context, address string) (*database.DB, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*connectTime)
	defer cancel()
	db, err := database.Open(ctx, address, connections)
	if err != nil {
		return nil, errors.New(connectionProblem(err))
	}
	return db, nil
}

func connectionProblem(err error) string {
	var refused *mysql.MySQLError
	var network *net.OpError
	switch {
	case errors.As(err, &refused):
		return fmt.Sprintf("database refused the connection (code %s)", refused.SQLState[:])
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out while connecting"
	case errors.As(err, &network):
		return "network error: " + reason(network)
	}
	return "could not connect"
}

func reason(err *net.OpError) string {
	cause := err.Error()
	return cause[strings.LastIndex(cause, ": ")+2:]
}

func MySQLVersion(ctx context.Context, db *database.DB) *string {
	found, err := database.First(ctx, db, database.Value[string], "SELECT VERSION()")
	if err != nil {
		return nil
	}
	return found
}

func MySQL(version *string) Check {
	const name = "mysql version"
	if version == nil {
		return Check{name, Skipped, "unknown"}
	}
	major, err := strconv.Atoi(strings.FieldsFunc(*version+".", func(letter rune) bool { return letter == '.' || letter == '-' })[0])
	if err != nil || major < oldestMySQL || strings.Contains(strings.ToLower(*version), "mariadb") {
		return Check{name, Failed, fmt.Sprintf("%s is not supported (MySQL %d.0 or newer is required)", *version, oldestMySQL)}
	}
	return Check{name, Fine, *version}
}

func Migrations(status *migrate.Status) Check {
	const name = "migrations"
	if len(status.Problems) > 0 {
		return Check{name, Failed, strings.Join(status.Problems, "; ")}
	}
	verdict := Fine
	if status.PendingTotal > 0 {
		verdict = Warning
	}
	return Check{name, verdict, fmt.Sprintf("%d core applied, %d pending (core and modules)", status.Kernel.Applied, status.PendingTotal)}
}

func Storage(ctx context.Context) Check {
	const name = "file storage"
	config, err := organization.Configuration(ctx)
	if err == nil {
		_, err = organization.Storage(ctx)
	}
	var refused *mysql.MySQLError
	if errors.As(err, &refused) && refused.Number == missingTable {
		return Check{name, Skipped, "the database has no tables yet"}
	}
	if err != nil {
		return Check{name, Failed, "invalid configuration: " + err.Error()}
	}
	driver := "S3 compatible"
	if config.Storage.Driver == storage.Local {
		driver = "local disk"
	}
	ctx, cancel := context.WithTimeout(ctx, storageTime)
	defer cancel()
	err = system.ProbeStorage(ctx)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return Check{name, Failed, driver + ": timed out"}
	case err != nil:
		return Check{name, Failed, driver + ": could not write a probe file (check permissions, bucket and credentials)"}
	}
	return Check{name, Fine, driver + ": write and delete succeeded"}
}

func Disks(ctx context.Context, least uint64) []Check {
	checks := []Check{}
	if config, err := organization.Configuration(ctx); err == nil && config.Storage.Driver == storage.Local {
		checks = append(checks, disk("disk space (file storage)", config.Storage.Path, least))
	}
	return append(checks, disk("disk space (working directory)", ".", least))
}

func disk(name, path string, least uint64) Check {
	free, known := available(path)
	if !known {
		return Check{name, Skipped, "could not read the free space"}
	}
	free /= megabyte
	verdict := Fine
	if free < least {
		verdict = Failed
	}
	return Check{name, verdict, fmt.Sprintf("%d MB free (minimum %d MB, UPGRADE_MIN_FREE_DISK_MB)", free, least)}
}

func mail(ctx context.Context) Check {
	const name = "smtp"
	type endpoint struct {
		host *string
		port *int64
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return Check{name, Skipped, noTable}
	}
	found, err := database.First(ctx, db, func(row database.Row) (one endpoint, err error) {
		return one, row.Scan(&one.host, &one.port)
	}, "SELECT JSON_UNQUOTE(JSON_EXTRACT(config, '$.host')), CAST(JSON_EXTRACT(config, '$.port') AS SIGNED) FROM integrations"+
		" WHERE provider_key = 'smtp' AND status IN ('active', 'error')")
	if err != nil || found == nil || found.host == nil || found.port == nil {
		return Check{name, Skipped, "outgoing email is not configured (Settings → Email)"}
	}
	address := net.JoinHostPort(*found.host, strconv.FormatInt(*found.port, 10))
	connection, err := (&net.Dialer{Timeout: connectTime}).DialContext(ctx, "tcp", address)
	if err == nil {
		connection.Close()
		return Check{name, Fine, address + " reachable (TCP)"}
	}
	var network *net.OpError
	if errors.As(err, &network) && !network.Timeout() {
		return Check{name, Failed, address + " unreachable: " + reason(network)}
	}
	return Check{name, Failed, address + " timed out"}
}

func encryption() Check {
	const name = "encryption key"
	ring, err := secrets.Installed()
	if err != nil {
		return Check{name, Failed, "APP_ENCRYPTION_KEY or APP_ENCRYPTION_PREVIOUS_KEYS is invalid"}
	}
	if _, configured := ring.CurrentKeyID(); !configured {
		return Check{name, Warning, "APP_ENCRYPTION_KEY is not configured: secrets cannot be stored"}
	}
	return Check{name, Fine, "APP_ENCRYPTION_KEY is valid"}
}

func late(age int64, most time.Duration) Verdict {
	if age > int64(most/time.Second) {
		return Failed
	}
	return Fine
}

func workers(ctx context.Context, db *database.DB, settings system.Settings) []Check {
	const heart, scheduler, queue = "worker heartbeat", "scheduler", "job queue"
	now, checks := clock.Now(), []Check{}
	seen, err := system.LastBeat(ctx, db, nil)
	switch {
	case err != nil:
		checks = append(checks, Check{heart, Skipped, noTable})
	case seen == nil:
		checks = append(checks, Check{heart, Failed, "no worker has reported (is `aphel worker` or `serve --with-worker` running?)"})
	default:
		age := system.Age(now, *seen)
		checks = append(checks, Check{heart, late(age, settings.WorkerSilence), fmt.Sprintf("last seen %ds ago", age)})
	}
	next, err := system.OldestSchedule(ctx, db)
	switch {
	case err != nil:
		checks = append(checks, Check{scheduler, Skipped, noTable})
	case next == nil:
		checks = append(checks, Check{scheduler, Failed, "never started"})
	case !next.Before(now):
		checks = append(checks, Check{scheduler, Fine, "recurring jobs are on time"})
	default:
		age := system.Age(now, *next)
		checks = append(checks, Check{scheduler, late(age, settings.SchedulerDelay), fmt.Sprintf("most overdue schedule is %ds late", age)})
	}
	overview, err := system.Overview(ctx)
	if err != nil {
		return append(checks, Check{queue, Skipped, noTable})
	}
	oldest := int64(0)
	if overview.OldestAge != nil {
		oldest = *overview.OldestAge
	}
	verdict := late(oldest, settings.QueueDelay)
	if verdict == Fine && overview.Failed > 0 {
		verdict = Warning
	}
	return append(checks, Check{queue, verdict, fmt.Sprintf("%d ready (oldest %ds), %d failed", overview.Pending, oldest, overview.Failed)})
}
