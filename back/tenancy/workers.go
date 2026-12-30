package tenancy

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"aphel/config"
	"aphel/system"
)

const retryStart = time.Minute

type companyWorker struct {
	tenant *Tenant
	stop   context.CancelFunc
}

type supervisor struct {
	control  *Control
	settings config.Worker
	slots    chan struct{}
	running  map[string]companyWorker
	failed   map[string]time.Time
	workers  sync.WaitGroup
}

func RunWorkers(ctx context.Context, control *Control, settings config.Worker) error {
	directory, err := Load(ctx, control)
	if err != nil {
		return err
	}
	concurrency := max(settings.Concurrency, 1)
	slog.InfoContext(ctx, "tenant workers started", "concurrency", concurrency)
	known := &supervisor{
		control: control, settings: settings, slots: make(chan struct{}, concurrency),
		running: map[string]companyWorker{}, failed: map[string]time.Time{},
	}
	for ctx.Err() == nil {
		known.reconcile(ctx, directory)
		select {
		case <-ctx.Done():
		case <-time.After(refreshEvery):
			if err := directory.Refresh(ctx); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "could not refresh the tenant directory", "error", err)
			}
		}
	}
	known.workers.Wait()
	slog.InfoContext(ctx, "tenant workers stopped")
	return nil
}

func (s *supervisor) reconcile(ctx context.Context, directory *Directory) {
	for id, running := range s.running {
		if !running.tenant.servedBy(directory.Tenant(id)) {
			slog.InfoContext(ctx, "stopping the tenant worker", "tenant", running.tenant.Slug)
			running.stop()
			delete(s.running, id)
		}
	}
	for _, one := range directory.Tenants() {
		_, running := s.running[one.ID]
		if running || !one.active() || time.Since(s.failed[one.ID]) < retryStart {
			continue
		}
		if err := s.start(ctx, one); err != nil {
			slog.ErrorContext(ctx, "could not start the tenant worker", "tenant", one.Slug, "error", err)
			s.failed[one.ID] = time.Now()
			continue
		}
		delete(s.failed, one.ID)
	}
}

func (s *supervisor) start(ctx context.Context, one *Tenant) error {
	worker, err := s.control.App.Worker(s.settings)
	if err != nil {
		return err
	}
	opened, err := s.control.Open(ctx, one)
	if err != nil {
		return err
	}
	worker.Beside, worker.Slots = system.Beat, s.slots
	ctx, stop := context.WithCancel(opened.In(ctx))
	s.running[one.ID] = companyWorker{one, stop}
	s.workers.Go(func() {
		defer opened.Close()
		if err := worker.Run(ctx); err != nil {
			slog.ErrorContext(ctx, "tenant worker stopped with an error", "tenant", one.Slug, "error", err)
		}
	})
	slog.InfoContext(ctx, "tenant worker started", "tenant", one.Slug)
	return nil
}
