package main

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const idleObservation = 6 * time.Second

var comparedHeaders = []string{
	"Content-Type", "Cache-Control", "Etag", "Location", "Set-Cookie", "Retry-After",
	"Www-Authenticate", "Content-Disposition", "Vary", "Link",
}

var calibrationPaths = []string{"/api/v1/auth/me", "/api/v1/people", "/api/v1/deals", "/api/v1/site", "/api/v1/objects", "/api/v1/tagging"}

type Comparison struct {
	db       *sql.DB
	log      *StatementLog
	sides    [2]*Side
	matcher  *Matcher
	service  *Service
	idle     map[string]bool
	reported map[string]bool
	cancel   context.CancelFunc
	steps    int
	failed   int
	accepted *Accepted
	queries  [2]int64
	rowsRead [2]int64
	elapsed  [2]time.Duration
	heaviest []heavyStep
}

type heavyStep struct {
	title   string
	queries [2]int64
}

func newComparison(ctx context.Context, db *sql.DB, options Options) (*Comparison, error) {
	if err := errors.Join(ensureKey(options.work), stayOffline()); err != nil {
		return nil, err
	}
	prepared, err := prepare(ctx, db, options)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	c := &Comparison{db: db, matcher: NewMatcher(), idle: map[string]bool{}, reported: map[string]bool{}, cancel: cancel}
	for index, binary := range []string{options.left, options.right} {
		name := []string{"left", "right"}[index]
		c.sides[index] = &Side{
			name: name, binary: binary, schema: options.schemas + "_" + name,
			port: options.port + index, server: Server{options.server.Address, options.schemas + "_" + name, sideSecret}, logs: options.work, packages: filepath.Join(options.packages, name),
			reference: index == 0,
		}
		c.sides[index].inherit(prepared)
	}
	if c.service, err = newService(c.sides); err != nil {
		return nil, err
	}
	err = c.both(func(_ int, side *Side) error {
		if err := restoreDatabase(ctx, db, options.base(), side.schema); err != nil {
			return err
		}
		if err := side.createUser(ctx, db); err != nil {
			return err
		}
		return side.start(ctx)
	})
	if err == nil {
		c.log, err = startLogging(ctx, db, c.sides[0].schema)
	}
	if err == nil {
		err = c.observeIdle(ctx)
	}
	if err == nil {
		err = c.calibrate(ctx)
	}
	if err != nil {
		c.stop()
		return nil, err
	}
	return c, nil
}

func (c *Comparison) background(statement string) bool {
	return statement == dispatchRequest || c.idle[statement]
}

func (c *Comparison) learnCaches(ctx context.Context, step Step, first [2]Activity) error {
	second, err := c.observe(ctx, func() error {
		return c.both(func(_ int, side *Side) error {
			_, err := side.send(ctx, step)
			return err
		})
	})
	if err != nil {
		return err
	}
	for index := range first {
		for statement := range first[index].statements {
			if second[index].statements[statement] == 0 && strings.HasPrefix(statement, "SELECT") {
				c.idle[statement] = true
				for side := range first {
					delete(first[side].statements, statement)
				}
			}
		}
	}
	return nil
}

func (c *Comparison) calibrate(ctx context.Context) error {
	for _, path := range calibrationPaths {
		step := Step{As: "admin", Method: http.MethodGet, Path: path}
		first, err := c.observe(ctx, func() error {
			return c.both(func(_ int, side *Side) error {
				_, err := side.send(ctx, step)
				return err
			})
		})
		if err != nil {
			return err
		}
		if err := c.learnCaches(ctx, step, first); err != nil {
			return err
		}
	}
	return nil
}

func (a Activity) total() (total int64) {
	for _, count := range a.statements {
		total += count
	}
	return total
}

func (c *Comparison) both(work func(int, *Side) error) error {
	var failures [2]error
	var group sync.WaitGroup
	for index, side := range c.sides {
		group.Go(func() { failures[index] = work(index, side) })
	}
	group.Wait()
	return errors.Join(failures[:]...)
}

func (c *Comparison) stop() {
	c.cancel()
	if c.log != nil {
		if err := c.log.stop(context.Background()); err != nil {
			fmt.Println("não consegui desligar o registro de consultas:", err)
		}
	}
	for _, side := range c.sides {
		side.stop()
	}
}

func (s *Side) stop() {
	if s.process == nil {
		return
	}
	for range 200 {
		if s.process.ProcessState != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (c *Comparison) observeIdle(ctx context.Context) error {
	var seen [2]map[string]bool
	for window := range seen {
		if err := c.log.restart(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(idleObservation):
		}
		seen[window] = map[string]bool{}
		for _, side := range c.sides {
			statements, err := c.log.read(ctx, side.server.User)
			if err != nil {
				return err
			}
			for statement := range statements {
				seen[window][statement] = true
			}
		}
	}
	for statement := range seen[1] {
		if seen[0][statement] {
			c.idle[statement] = true
		}
	}
	return nil
}

func (c *Comparison) observe(ctx context.Context, work func() error) (activity [2]Activity, err error) {
	if err = c.log.restart(ctx); err != nil {
		return activity, err
	}
	before, err := c.activity(ctx)
	if err != nil {
		return activity, err
	}
	if err = work(); err != nil {
		return activity, err
	}
	after, err := c.activity(ctx)
	for index := range after {
		activity[index] = after[index].since(before[index])
		maps.DeleteFunc(activity[index].statements, func(statement string, _ int64) bool { return c.background(statement) })
	}
	return activity, err
}

func (c *Comparison) activity(ctx context.Context) (activity [2]Activity, err error) {
	err = c.both(func(index int, side *Side) error {
		var err error
		activity[index], err = c.log.activity(ctx, side.schema, side.server.User)
		return err
	})
	return activity, err
}

func (c *Comparison) play(ctx context.Context, scenario Scenario) error {
	fmt.Printf("\n%s\n", scenario.Name)
	c.accepted.scenario = scenario.Name
	for _, step := range scenario.Steps {
		if err := c.step(ctx, step); err != nil {
			return fmt.Errorf("%s: %w", step.title(), err)
		}
	}
	return nil
}

func (c *Comparison) step(ctx context.Context, step Step) error {
	if step.Answers != nil {
		return c.prepareAnswers(step)
	}
	if step.Load != nil && step.SQL != "" {
		return c.both(func(_ int, side *Side) error { return side.arrange(ctx, c.db, step.SQL) })
	}
	if step.Load != nil {
		return c.load(ctx, step)
	}
	var differences []Difference
	activity, err := c.observe(ctx, func() (err error) {
		if step.SQL != "" {
			time.Sleep(step.untilFreshMinute(time.Now()))
			return c.both(func(_ int, side *Side) error { return side.arrange(ctx, c.db, step.SQL) })
		}
		if step.Worker {
			return c.both(func(_ int, side *Side) error { return side.drain(ctx, c.db) })
		}
		differences, err = c.request(ctx, step)
		return err
	})
	if err != nil {
		return err
	}
	if step.Method == http.MethodGet && activity[1].total() > activity[0].total() {
		if err := c.learnCaches(ctx, step, activity); err != nil {
			return err
		}
	}
	stored, err := c.stored(ctx, activity)
	if err != nil {
		return err
	}
	differences = append(append(differences, c.exchanged()...), c.unreported(stored)...)
	if step.sent() {
		differences = append(differences, c.countQueries(step, activity)...)
	}
	c.report(step, differences)
	return nil
}

func (c *Comparison) request(ctx context.Context, step Step) ([]Difference, error) {
	var replies [2]Reply
	err := c.both(func(index int, side *Side) error {
		reply, err := side.send(ctx, step)
		replies[index] = reply
		c.elapsed[index] += reply.Elapsed
		return err
	})
	if errors.Is(err, errUnknownVariable) && step.Expect < 0 {
		return nil, nil
	}
	if errors.Is(err, errUnknownVariable) {
		return []Difference{{"cenário", err.Error(), ""}}, nil
	}
	if err != nil {
		return nil, err
	}
	left, right := replies[0], replies[1]
	if step.Expect > 0 && left.Status != step.Expect {
		return []Difference{{"o cenário esperava", strconv.Itoa(step.Expect), strconv.Itoa(left.Status) + " " + string(left.Body)}}, nil
	}
	if left.Status != right.Status {
		return []Difference{{"status", strconv.Itoa(left.Status) + " " + string(left.Body), strconv.Itoa(right.Status) + " " + string(right.Body)}}, nil
	}
	if step.Expect < 0 {
		fmt.Printf("  %d   %s\n", left.Status, clip(string(left.Body)))
		if left.Status >= http.StatusBadRequest {
			step.Save = nil
		}
	}
	differences := compareBodies(c.matcher, left.Body, right.Body)
	for _, name := range comparedHeaders {
		l, r := strings.Join(left.Headers.Values(name), "\n"), strings.Join(right.Headers.Values(name), "\n")
		generated := name == "Etag" && len(differences) == 0 && !bytes.Equal(left.Body, right.Body)
		if !generated && !c.matcher.Text(l, r) {
			differences = append(differences, Difference{name, l, r})
		}
	}
	return differences, c.both(func(index int, side *Side) error { return side.save(step, replies[index]) })
}

func (c *Comparison) stored(ctx context.Context, activity [2]Activity) ([]Difference, error) {
	written := map[string]bool{}
	for index := range c.sides {
		for table := range activity[index].writes {
			written[table] = true
		}
	}
	var differences []Difference
	for _, name := range slices.Sorted(maps.Keys(written)) {
		var tables [2]*Table
		err := c.both(func(index int, side *Side) error {
			var err error
			tables[index], err = loadTable(ctx, c.db, side.schema, name)
			return err
		})
		if err != nil {
			return nil, err
		}
		differences = append(differences, compareTables(c.matcher, tables[0], tables[1])...)
	}
	return differences, nil
}

func (c *Comparison) countQueries(step Step, activity [2]Activity) []Difference {
	var totals [2]int64
	for index := range c.sides {
		totals[index] = activity[index].total()
		c.queries[index] += totals[index]
		c.rowsRead[index] += activity[index].rowsRead
	}
	c.heaviest = append(c.heaviest, heavyStep{step.title(), totals})
	if totals[1] <= totals[0] {
		return nil
	}
	var extra []string
	for _, statement := range slices.Sorted(maps.Keys(activity[1].statements)) {
		if added := activity[1].statements[statement] - activity[0].statements[statement]; added > 0 {
			extra = append(extra, fmt.Sprintf("+%d %s", added, clip(statement)))
		}
	}
	return []Difference{{"consultas a mais", strconv.FormatInt(totals[0], 10), strconv.FormatInt(totals[1], 10) + " " + strings.Join(extra, "; ")}}
}

func (c *Comparison) report(step Step, differences []Difference) {
	c.steps++
	if len(differences) == 0 {
		fmt.Printf("  ok    %s\n", step.title())
		return
	}
	refused, accepted := c.accepted.split(step.title(), differences)
	mark := "ACEITA"
	if len(refused) > 0 {
		c.failed++
		mark = "FALHA"
	}
	fmt.Printf("  %s %s\n", mark, step.title())
	for _, difference := range refused {
		fmt.Printf("        %s\n", difference)
	}
	for _, difference := range accepted {
		fmt.Printf("        (aceita) %s\n", difference)
	}
}

func (c *Comparison) unreported(stored []Difference) []Difference {
	return slices.DeleteFunc(stored, func(difference Difference) bool {
		text := difference.String()
		known := c.reported[text]
		c.reported[text] = true
		return known
	})
}

func (c *Comparison) summary() int {
	fmt.Printf("\n%d passos, %d com diferença\n", c.steps, c.failed)
	for index, side := range c.sides {
		fmt.Printf("%-5s  %d consultas, %d linhas lidas, %s respondendo\n", side.name,
			c.queries[index], c.rowsRead[index], c.elapsed[index].Round(time.Millisecond))
	}
	slices.SortFunc(c.heaviest, func(a, b heavyStep) int { return cmp.Compare(b.queries[0], a.queries[0]) })
	fmt.Println("mais consultas:")
	for _, step := range c.heaviest[:min(8, len(c.heaviest))] {
		fmt.Printf("  %5d | %5d  %s\n", step.queries[0], step.queries[1], step.title)
	}
	return c.failed
}
