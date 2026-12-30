package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	"aphel/cli"
	"aphel/clock"
	"aphel/doctor"
	"aphel/fault"
	"aphel/identity"
	"aphel/organization/settings"
	"aphel/secrets"
	"aphel/system"
)

const (
	keySize   = 32
	probeTime = 3 * time.Second
)

var doctorCommand = cli.Command{
	Name: "doctor", Reach: cli.OneTenant,
	About: "Print a sanitized diagnostic report (no secrets) to attach to issues",
	Prepare: cli.Plain(func(ctx context.Context, call *cli.Call) error {
		problem := "DATABASE_URL is not configured"
		if call.Settings.DatabaseURL != "" || call.Settings.MultiTenant() {
			address, err := call.Address(ctx)
			if err != nil {
				return err
			}
			db, err := doctor.Connect(ctx, address)
			if err == nil {
				defer db.Close()
				ctx, err := call.On(ctx, db)
				if err != nil {
					return err
				}
				call.Printf("%s", doctor.Examine(ctx, call.App, db))
				return nil
			}
			problem = err.Error()
		}
		call.Printf("%s", doctor.Unreachable(call.App, problem))
		return nil
	}),
}

var generateKeyCommand = cli.Command{
	Name: "secrets generate-key", Offline: true,
	About: "Print a new random value for APP_ENCRYPTION_KEY",
	Prepare: cli.Plain(func(_ context.Context, call *cli.Call) error {
		key := make([]byte, keySize)
		rand.Read(key)
		call.Printf("%s\n", base64.StdEncoding.EncodeToString(key))
		return nil
	}),
}

var rotateCommand = cli.Command{
	Name: "secrets rotate", Reach: cli.OneTenant,
	About: "Re-encrypt every stored secret with APP_ENCRYPTION_KEY (old keys must be in APP_ENCRYPTION_PREVIOUS_KEYS)",
	Prepare: cli.Plain(func(ctx context.Context, call *cli.Call) error {
		ctx, db, err := call.Open(ctx)
		if err != nil {
			return err
		}
		report, err := secrets.Rotate(ctx, db)
		if err != nil {
			return err
		}
		slog.InfoContext(ctx, "re-encrypted the stored secrets", "rotated", report.Rotated, "stored", report.Current)
		factors, err := identity.RotateFactors(ctx, db)
		if err != nil {
			return err
		}
		slog.InfoContext(ctx, "re-encrypted the two-factor secrets", "rotated", factors)
		return nil
	}),
}

var mountsCommand = cli.Command{
	Name: "mounts reset", Reach: cli.OneTenant,
	About: "Serve the internal app at / again (use when a wrong base path left it unreachable)",
	Prepare: cli.Plain(func(ctx context.Context, call *cli.Call) error {
		ctx, _, err := call.Open(ctx)
		if err != nil {
			return err
		}
		address, err := settings.ResetAppPath(ctx)
		if err != nil {
			return err
		}
		slog.InfoContext(ctx, "the internal app is served at the root again; restart is not needed", "address", address+"/")
		return nil
	}),
}

var healthcheckCommand = cli.Command{
	Name:  "healthcheck",
	About: "Exit 0 when the local HTTP server (or, with --worker, this host's worker) is healthy",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		ready := flags.Bool("ready", false, "Check /_aphel/health/ready (database, storage, worker and scheduler) instead of /_aphel/health")
		worker := flags.Bool("worker", false, "Check the heartbeat of the worker running on this host instead of the HTTP server")
		return func(ctx context.Context, call *cli.Call) (err error) {
			var found string
			switch {
			case *ready && *worker:
				return fault.New(fault.Validation, "", "--ready cannot be used with --worker")
			case *worker:
				found, err = checkWorker(ctx, call)
			default:
				found, err = checkServer(ctx, call.Settings.Address, *ready)
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, "unhealthy:", err)
				return cli.ErrReported
			}
			call.Printf("healthy: %s\n", found)
			return nil
		}
	},
}

func checkServer(ctx context.Context, address string, ready bool) (string, error) {
	listening, err := netip.ParseAddrPort(address)
	if err != nil {
		return "", err
	}
	if host := listening.Addr(); host.IsUnspecified() {
		local := netip.IPv6Loopback()
		if host.Is4() {
			local = netip.AddrFrom4([4]byte{127, 0, 0, 1})
		}
		listening = netip.AddrPortFrom(local, listening.Port())
	}
	path := "http://" + listening.String() + "/_aphel/health"
	if ready {
		path += "/ready"
	}
	client := &http.Client{
		Timeout:       probeTime,
		Transport:     &http.Transport{Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	answer, err := client.Do(request)
	if err != nil {
		if known, ok := err.(net.Error); ok && known.Timeout() {
			return "", fmt.Errorf("%s timed out", path)
		}
		return "", fmt.Errorf("%s is not reachable", path)
	}
	answer.Body.Close()
	found := fmt.Sprintf("%s answered %d", path, answer.StatusCode)
	if answer.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("%s", found)
	}
	return found, nil
}

func checkWorker(ctx context.Context, call *cli.Call) (string, error) {
	if call.Settings.DatabaseURL == "" {
		return "", fmt.Errorf("DATABASE_URL is not configured")
	}
	db, err := doctor.Connect(ctx, call.Settings.DatabaseURL)
	if err != nil {
		return "", err
	}
	defer db.Close()
	host, scope := system.Hostname(), "any host"
	if host != nil {
		scope = "host " + *host
	}
	seen, err := system.LastBeat(ctx, db, host)
	if err != nil {
		return "", fmt.Errorf("could not read the worker heartbeats")
	}
	if seen == nil {
		return "", fmt.Errorf("no worker heartbeat recorded for %s", scope)
	}
	age, limit := system.Age(clock.Now(), *seen), int64(system.FromEnvironment().WorkerSilence/time.Second)
	if age > limit {
		return "", fmt.Errorf("the worker on %s was last seen %ds ago (limit %ds)", scope, age, limit)
	}
	return fmt.Sprintf("the worker on %s was seen %ds ago", scope, age), nil
}
