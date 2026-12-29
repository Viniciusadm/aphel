package main

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	startTimeout = 60 * time.Second
	drainTimeout = 60 * time.Second
	stuckSeconds = 8
	idlePolls    = 15
	publicHost   = "aphel.localhost"
)

type Side struct {
	name      string
	binary    string
	schema    string
	port      int
	server    Server
	logs      string
	packages  string
	variables map[string]string
	cookies   map[string]map[string]string
	process   *exec.Cmd
	reference bool
}

const sideSecret = "aphel-compare"

type Server struct {
	Address string
	User    string
	Secret  string
}

type Reply struct {
	Status  int
	Headers http.Header
	Body    []byte
	Elapsed time.Duration
}

func (s *Side) command(ctx context.Context, arguments ...string) (*exec.Cmd, error) {
	log, err := os.OpenFile(filepath.Join(s.logs, s.name+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, s.binary, arguments...)
	command.Dir = s.logs
	command.Env = append(os.Environ(),
		fmt.Sprintf("DATABASE_URL=mysql://%s:%s@%s/%s", s.server.User, s.server.Secret, s.server.Address, s.schema),
		fmt.Sprintf("HTTP_PORT=%d", s.port),
		"HTTP_HOST=127.0.0.1",
		"RUN_MIGRATIONS=false",
		"WORKER_POLL_INTERVAL_MS=50",
		"WORKER_CONCURRENCY=1",
		"NO_COLOR=1",
		"WEBHOOKS_ALLOW_PRIVATE_NETWORKS=true",
	)
	command.Stdout, command.Stderr = log, log
	command.Cancel = func() error { return command.Process.Signal(syscall.SIGTERM) }
	command.WaitDelay = 15 * time.Second
	return command, nil
}

func (s *Side) migrate(ctx context.Context) error {
	command, err := s.command(ctx, "migrate")
	if err != nil {
		return err
	}
	return command.Run()
}

func (s *Side) start(ctx context.Context) error {
	command, err := s.command(ctx, "serve")
	if err != nil {
		return err
	}
	if err := command.Start(); err != nil {
		return err
	}
	s.process = command
	exited := make(chan error, 1)
	go func() { exited <- command.Wait() }()
	deadline := time.After(startTimeout)
	for {
		response, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/_aphel/health", s.port))
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case err := <-exited:
			return fmt.Errorf("%s stopped while starting: %w", s.name, errors.Join(err, errors.New("see its log")))
		case <-deadline:
			return fmt.Errorf("%s did not become ready", s.name)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s *Side) send(ctx context.Context, step Step) (Reply, error) {
	return s.sendWith(ctx, http.DefaultTransport, step)
}

func (s *Side) sendWith(ctx context.Context, transport http.RoundTripper, step Step) (Reply, error) {
	path, err := expand(step.Path, s.variables)
	if err != nil {
		return Reply{}, err
	}
	body, err := expand(cmp.Or(step.Text, string(step.Body)), s.variables)
	if err != nil {
		return Reply{}, err
	}
	kind := "application/json"
	if step.Package != "" {
		if body, kind, err = s.upload(step.Package); err != nil {
			return Reply{}, err
		}
	}
	request, err := http.NewRequestWithContext(ctx, step.Method, fmt.Sprintf("http://127.0.0.1:%d%s", s.port, path), strings.NewReader(body))
	if err != nil {
		return Reply{}, err
	}
	request.Host = publicHost
	request.Header.Set("X-Requested-With", "aphel")
	request.Header.Set("User-Agent", "aphel-compare")
	if body != "" {
		request.Header.Set("Content-Type", kind)
	}
	for name, value := range step.Headers {
		if value, err = expand(value, s.variables); err != nil {
			return Reply{}, err
		}
		if request.Header.Set(name, value); name == "Host" {
			request.Host = value
		}
	}
	for name, value := range s.cookies[step.As] {
		request.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	started := time.Now()
	response, err := transport.RoundTrip(request)
	if err != nil {
		return Reply{}, err
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	reply := Reply{response.StatusCode, response.Header, content, time.Since(started)}
	if step.Load == nil {
		s.remember(step.As, response.Cookies())
	}
	return reply, err
}

func (s *Side) upload(name string) (body, kind string, err error) {
	content, err := os.ReadFile(filepath.Join(s.packages, name))
	if err != nil {
		return "", "", err
	}
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	part, err := writer.CreateFormFile("package", name)
	if err != nil {
		return "", "", err
	}
	_, _ = part.Write(content)
	if err := writer.Close(); err != nil {
		return "", "", err
	}
	return form.String(), writer.FormDataContentType(), nil
}

func (s *Side) remember(actor string, cookies []*http.Cookie) {
	if actor == "" || len(cookies) == 0 {
		return
	}
	jar := s.cookies[actor]
	if jar == nil {
		jar = map[string]string{}
		s.cookies[actor] = jar
	}
	for _, cookie := range cookies {
		if cookie.MaxAge < 0 || cookie.Value == "" {
			delete(jar, cookie.Name)
			continue
		}
		jar[cookie.Name] = cookie.Value
	}
}

func (s *Side) save(step Step, reply Reply) error {
	if len(step.Save) == 0 {
		return nil
	}
	document, unreadable := decode(bytes.TrimSpace(reply.Body))
	for name, path := range step.Save {
		if parameter, found := strings.CutPrefix(path, "Location:"); found {
			address, err := url.Parse(reply.Headers.Get("Location"))
			if err != nil {
				return fmt.Errorf("%s: %w", step.title(), err)
			}
			s.variables[name] = address.Query().Get(parameter)
			continue
		}
		if unreadable != nil {
			return fmt.Errorf("%s: %w", step.title(), unreadable)
		}
		value, err := lookup(document, path)
		if err != nil && step.Expect < 0 {
			fmt.Printf("  sem %s: %s\n", name, err)
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", step.title(), err)
		}
		s.variables[name] = value
	}
	return nil
}

func (s *Side) arrange(ctx context.Context, db *sql.DB, written string) error {
	statement, err := expand(written, s.variables)
	if err != nil {
		return err
	}
	connection, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer connection.Close()
	if _, err := connection.ExecContext(ctx, "USE `"+s.schema+"`"); err != nil {
		return err
	}
	_, err = connection.ExecContext(ctx, statement)
	return err
}

func (s *Side) drain(ctx context.Context, db *sql.DB) error {
	ctx, cancel := context.WithTimeout(ctx, drainTimeout)
	defer cancel()
	working, stop := context.WithCancel(ctx)
	defer stop()
	worker, err := s.command(working, "worker")
	if err != nil {
		return err
	}
	if err := worker.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- worker.Wait() }()
	for quiet, idle := 0, 0; quiet < 5; {
		select {
		case err := <-exited:
			return fmt.Errorf("%s worker stopped early: %w", s.name, errors.Join(err, errors.New("see its log")))
		case <-ctx.Done():
			return fmt.Errorf("%s worker did not finish its queue: %w", s.name, ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
		events, due, err := s.pending(ctx, db)
		if err != nil {
			return err
		}
		if idle++; events == 0 || due > 0 {
			idle = 0
		}
		if idle == idlePolls {
			idle = 0
			if err := s.requestDispatch(ctx, db); err != nil {
				return err
			}
		}
		if quiet++; events+due > 0 {
			quiet = 0
			if err := s.finishStuckJobs(ctx, db); err != nil {
				return err
			}
		}
	}
	stop()
	<-exited
	return s.postponeRetries(ctx, db)
}

func (s *Side) postponeRetries(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, "UPDATE `"+s.schema+"`.jobs SET run_at = run_at + INTERVAL 1 DAY WHERE finished_at IS NULL AND failed_at IS NULL "+
		"AND attempts > 0 AND last_error IS NOT NULL AND run_at < UTC_TIMESTAMP(6) + INTERVAL 12 HOUR")
	return err
}

func (s *Side) finishStuckJobs(ctx context.Context, db *sql.DB) error {
	if !s.reference {
		return nil
	}
	schema := "`" + s.schema + "`"
	var stuck sql.NullString
	err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT MIN(id) FROM %s.jobs WHERE finished_at IS NULL AND failed_at IS NULL
		AND locked_at < UTC_TIMESTAMP(6) - INTERVAL %d SECOND`, schema, stuckSeconds)).Scan(&stuck)
	if err != nil || !stuck.Valid {
		return err
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`UPDATE %s.jobs SET finished_at = UTC_TIMESTAMP(6), locked_at = NULL,
		locked_by = NULL, unique_key = NULL WHERE id = ? AND finished_at IS NULL`, schema), stuck.String); err != nil {
		return err
	}
	fmt.Println("  aviso a referência perdeu a conclusão de um job (conflito conhecido do Rust); concluído pelo comparador")
	return nil
}

func (s *Side) requestDispatch(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, "INSERT INTO `"+s.schema+"`.jobs (id, queue, kind, payload, max_attempts, run_at) VALUES (UUID(), 'default', 'outbox.dispatch', '{}', 1, UTC_TIMESTAMP(6))")
	return err
}

func (s *Side) pending(ctx context.Context, db *sql.DB) (events, due int, err error) {
	statement := strings.ReplaceAll(`SELECT
		(SELECT COUNT(*) FROM #.domain_events WHERE dispatched_at IS NULL),
		(SELECT COUNT(*) FROM #.jobs WHERE finished_at IS NULL AND failed_at IS NULL AND run_at <= UTC_TIMESTAMP(6))`, "#", "`"+s.schema+"`")
	err = db.QueryRowContext(ctx, statement).Scan(&events, &due)
	return events, due, err
}

func (s *Side) inherit(prepared Prepared) {
	s.variables = maps.Clone(prepared.Variables)
	s.cookies = map[string]map[string]string{}
	for actor, jar := range prepared.Cookies {
		s.cookies[actor] = maps.Clone(jar)
	}
}

func (s *Side) createUser(ctx context.Context, db *sql.DB) error {
	return executeAll(ctx, db,
		fmt.Sprintf("CREATE USER IF NOT EXISTS '%s'@'%%' IDENTIFIED BY '%s'", s.server.User, s.server.Secret),
		fmt.Sprintf("GRANT ALL PRIVILEGES ON `%s`.* TO '%s'@'%%'", s.schema, s.server.User),
	)
}
