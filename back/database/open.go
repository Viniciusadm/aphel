package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

const (
	idleTimeout    = time.Minute
	lifetime       = 5 * time.Minute
	connectTimeout = 10 * time.Second
	sqlMode        = "(SELECT CONCAT(@@sql_mode, ',PIPES_AS_CONCAT,NO_ENGINE_SUBSTITUTION'))"
)

type DB struct {
	pool     *sql.DB
	settings *mysql.Config
}

func Open(ctx context.Context, address string, connections int) (*DB, error) {
	settings, err := parse(address)
	if err != nil {
		return nil, err
	}
	return connect(ctx, settings, connections)
}

func connect(ctx context.Context, settings *mysql.Config, connections int) (*DB, error) {
	connector, err := mysql.NewConnector(settings)
	if err != nil {
		return nil, fmt.Errorf("invalid database address: %w", err)
	}
	pool := sql.OpenDB(connector)
	pool.SetMaxOpenConns(connections)
	pool.SetMaxIdleConns(connections)
	pool.SetConnMaxIdleTime(idleTimeout)
	pool.SetConnMaxLifetime(lifetime)
	if err := pool.PingContext(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("could not connect to the database: %w", err), pool.Close())
	}
	return &DB{pool: pool, settings: settings}, nil
}

func (d *DB) Close() error { return d.pool.Close() }

func parse(address string) (*mysql.Config, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "mysql" || parsed.Host == "" {
		return nil, errors.New("the database address must look like mysql://user:password@host:port/name")
	}
	settings := mysql.NewConfig()
	settings.Net = "tcp"
	settings.Addr = parsed.Host
	if parsed.Port() == "" {
		settings.Addr += ":3306"
	}
	settings.User = parsed.User.Username()
	settings.Passwd, _ = parsed.User.Password()
	settings.DBName = strings.TrimPrefix(parsed.Path, "/")
	settings.Collation = "utf8mb4_unicode_ci"
	settings.Loc = time.UTC
	settings.ParseTime = true
	settings.InterpolateParams = true
	settings.ClientFoundRows = true
	settings.Timeout = connectTimeout
	settings.Params = map[string]string{"time_zone": "'+00:00'", "sql_mode": sqlMode}
	switch strings.ToLower(parsed.Query().Get("ssl-mode")) {
	case "", "preferred":
		settings.TLSConfig = "preferred"
	case "disabled":
		settings.TLSConfig = "false"
	case "required":
		settings.TLSConfig = "skip-verify"
	default:
		settings.TLSConfig = "true"
	}
	return settings, settings.Apply(mysql.TimeTruncate(time.Microsecond))
}
