package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	_ "github.com/go-sql-driver/mysql"
)

type Options struct {
	left      string
	right     string
	setup     string
	work      string
	packages  string
	server    Server
	port      int
	schemas   string
	scenarios []string
	accepted  string
	accept    bool
}

func main() {
	var options Options
	flag.StringVar(&options.left, "left", "", "reference binary (Rust)")
	flag.StringVar(&options.right, "right", "", "binary under test")
	flag.StringVar(&options.setup, "setup", "compare/scenarios/setup.json", "requests that prepare the database, sent only to the reference")
	flag.StringVar(&options.work, "work", "", "folder for logs and the prepared state")
	flag.StringVar(&options.packages, "packages", "", "folder with left/ and right/, the plugin packages built for each side")
	flag.StringVar(&options.server.Address, "mysql", "127.0.0.1:3306", "MySQL address")
	flag.StringVar(&options.server.User, "user", "root", "MySQL user allowed to create databases and read performance_schema")
	flag.IntVar(&options.port, "port", 3981, "first of two free HTTP ports")
	flag.StringVar(&options.schemas, "schemas", "aphel_compare", "start of the names of the databases and users, to run several comparisons at once")
	flag.StringVar(&options.accepted, "accepted", "compare/accepted.json", "differences already read and accepted")
	flag.BoolVar(&options.accept, "accept", false, "add every difference found to the accepted ones")
	flag.Parse()
	options.server.Secret = os.Getenv("COMPARE_MYSQL_PASSWORD")
	options.scenarios = flag.Args()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	differences, err := run(ctx, options)
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(2)
	}
	if differences > 0 {
		os.Exit(1)
	}
}

func run(ctx context.Context, options Options) (int, error) {
	if options.left == "" || options.right == "" || options.work == "" || len(options.scenarios) == 0 {
		return 0, fmt.Errorf("-left, -right, -work and at least one scenario are required")
	}
	for _, path := range []*string{&options.left, &options.right, &options.work, &options.packages} {
		absolute, err := filepath.Abs(*path)
		if err != nil {
			return 0, err
		}
		*path = absolute
	}
	if err := os.MkdirAll(options.work, 0o700); err != nil {
		return 0, err
	}
	db, err := sql.Open("mysql", fmt.Sprintf("%s:%s@tcp(%s)/?time_zone=%%27%%2B00%%3A00%%27", options.server.User, options.server.Secret, options.server.Address))
	if err != nil {
		return 0, err
	}
	defer db.Close()
	comparison, err := newComparison(ctx, db, options)
	if err != nil {
		return 0, err
	}
	defer comparison.stop()
	if comparison.accepted, err = loadAccepted(options.accepted, options.accept); err != nil {
		return 0, err
	}
	for _, path := range options.scenarios {
		scenario, err := loadScenario(path)
		if err != nil {
			return 0, err
		}
		if err := comparison.play(ctx, scenario); err != nil {
			return 0, fmt.Errorf("%s: %w", scenario.Name, err)
		}
	}
	return comparison.summary(), comparison.accepted.save()
}
