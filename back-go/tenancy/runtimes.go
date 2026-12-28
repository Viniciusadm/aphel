package tenancy

import (
	"context"
	"log/slog"
	"sync"

	"aphel/fault"
)

type slot struct {
	tenant  *Tenant
	opening sync.Mutex
	opened  *Opened
	users   sync.RWMutex
	stopped bool
}

type Runtimes struct {
	control *Control
	mutex   sync.Mutex
	slots   map[string]*slot
}

func NewRuntimes(control *Control) *Runtimes {
	return &Runtimes{control: control, slots: map[string]*slot{}}
}

func unavailable(message string) error {
	return fault.New(fault.Unavailable, "tenant_unavailable", message)
}

func (r *Runtimes) slot(one *Tenant) *slot {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	known := r.slots[one.ID]
	if known != nil && known.tenant.servedBy(one) {
		return known
	}
	if known != nil {
		known.stop()
	}
	known = &slot{tenant: one}
	r.slots[one.ID] = known
	return known
}

func (r *Runtimes) Use(ctx context.Context, one *Tenant) (*Opened, func(), error) {
	if !one.active() {
		return nil, nil, unavailable("this organization is not available")
	}
	chosen := r.slot(one)
	if !chosen.users.TryRLock() {
		return nil, nil, unavailable("this organization is not available")
	}
	opened, err := chosen.open(ctx, r.control)
	if err != nil {
		chosen.users.RUnlock()
		return nil, nil, err
	}
	return opened, chosen.users.RUnlock, nil
}

func (s *slot) open(ctx context.Context, control *Control) (*Opened, error) {
	s.opening.Lock()
	defer s.opening.Unlock()
	if s.stopped {
		return nil, unavailable("this organization is not available")
	}
	if s.opened != nil {
		return s.opened, nil
	}
	opened, err := control.Open(context.WithoutCancel(ctx), s.tenant)
	if err != nil {
		return nil, err
	}
	s.opened = opened
	slog.InfoContext(ctx, "tenant runtime started", "tenant", s.tenant.Slug)
	return opened, nil
}

func (s *slot) stop() {
	go func() {
		s.users.Lock()
		defer s.users.Unlock()
		s.opening.Lock()
		defer s.opening.Unlock()
		s.stopped = true
		if s.opened != nil {
			s.opened.Close()
			slog.Info("tenant runtime stopped", "tenant", s.tenant.Slug)
		}
	}()
}

func (s *slot) allowPlugins(allowed bool) {
	s.opening.Lock()
	defer s.opening.Unlock()
	if s.opened != nil {
		s.opened.Current.AllowPlugins(allowed)
	}
}

func (r *Runtimes) Retain(directory *Directory) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	for id, known := range r.slots {
		current := directory.Tenant(id)
		if !known.tenant.servedBy(current) {
			known.stop()
			delete(r.slots, id)
			continue
		}
		go known.allowPlugins(current.Plugins)
	}
}

func (r *Runtimes) Clear() {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	for id, known := range r.slots {
		known.stop()
		delete(r.slots, id)
	}
}
