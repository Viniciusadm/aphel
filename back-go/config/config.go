package config

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Address       string
	DatabaseURL   string
	Control       Control
	RunMigrations bool
	Worker        Worker
	Encryption    Encryption
	Outbound      Outbound
}

type Control struct {
	DatabaseURL       string
	ConsoleHost       string
	TenantConnections int
	ExportDirectory   string
}

type Worker struct {
	Concurrency       int
	PollInterval      time.Duration
	JobTimeout        time.Duration
	SchedulerInterval time.Duration
}

type Encryption struct {
	Key      string
	Previous []string
}

type Outbound struct {
	AllowPrivateNetworks bool
	Timeout              time.Duration
}

func FromEnvironment() (Config, error) {
	host, err := netip.ParseAddr(text("HTTP_HOST"))
	if err != nil {
		host = netip.MustParseAddr("127.0.0.1")
	}
	loaded := Config{
		Address:       net.JoinHostPort(host.String(), strconv.Itoa(number("HTTP_PORT", 3001, 1))),
		DatabaseURL:   text("DATABASE_URL"),
		RunMigrations: enabled("RUN_MIGRATIONS", true),
		Control: Control{
			DatabaseURL:       text("CONTROL_DATABASE_URL"),
			ConsoleHost:       text("CONSOLE_HOST"),
			TenantConnections: number("TENANT_DATABASE_MAX_CONNECTIONS", 10, 1),
			ExportDirectory:   fallback("TENANT_EXPORT_DIR", "storage/tenant-exports"),
		},
		Worker: Worker{
			Concurrency:       number("WORKER_CONCURRENCY", 4, 1),
			PollInterval:      time.Duration(number("WORKER_POLL_INTERVAL_MS", 1000, 0)) * time.Millisecond,
			JobTimeout:        time.Duration(number("WORKER_JOB_TIMEOUT_SECS", 300, 0)) * time.Second,
			SchedulerInterval: time.Duration(number("SCHEDULER_INTERVAL_SECS", 5, 0)) * time.Second,
		},
		Encryption: EncryptionFromEnvironment(),
		Outbound:   OutboundFromEnvironment(),
	}
	return loaded, loaded.validate()
}

func OutboundFromEnvironment() Outbound {
	return Outbound{AllowPrivateNetworks: enabled("WEBHOOKS_ALLOW_PRIVATE_NETWORKS", false), Timeout: 10 * time.Second}
}

func EncryptionFromEnvironment() Encryption {
	return Encryption{Key: text("APP_ENCRYPTION_KEY"), Previous: list("APP_ENCRYPTION_PREVIOUS_KEYS")}
}

func PluginCacheDirectory() string { return fallback("PLUGIN_CACHE_DIR", "storage/plugin-cache") }

func (c Config) MultiTenant() bool { return c.Control.DatabaseURL != "" }

func (c Config) validate() error {
	if c.DatabaseURL != "" && c.MultiTenant() {
		return errors.New("DATABASE_URL and CONTROL_DATABASE_URL are mutually exclusive: set DATABASE_URL for a single organization or CONTROL_DATABASE_URL to serve many")
	}
	if c.Control.ConsoleHost != "" && !c.MultiTenant() {
		return errors.New("CONSOLE_HOST requires CONTROL_DATABASE_URL")
	}
	return nil
}

func text(name string) string { return strings.TrimSpace(os.Getenv(name)) }

func fallback(name, value string) string {
	if set := text(name); set != "" {
		return set
	}
	return value
}

func number(name string, value, minimum int) int {
	parsed, err := strconv.Atoi(text(name))
	if err != nil || parsed < minimum {
		return value
	}
	return parsed
}

func enabled(name string, value bool) bool {
	set, present := os.LookupEnv(name)
	if !present {
		return value
	}
	switch strings.ToLower(strings.TrimSpace(set)) {
	case "0", "false", "no", "off":
		return false
	}
	return true
}

func list(name string) []string {
	var values []string
	for value := range strings.SplitSeq(text(name), ",") {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

type Mail struct {
	Host     string
	Port     int
	Security string
	Username string
	Password string
	From     string
}

func MailFromEnvironment() Mail {
	return Mail{
		Host:     text("SMTP_HOST"),
		Port:     number("SMTP_PORT", 0, 1),
		Security: text("SMTP_SECURITY"),
		Username: text("SMTP_USERNAME"),
		Password: os.Getenv("SMTP_PASSWORD"),
		From:     text("SMTP_FROM"),
	}
}
