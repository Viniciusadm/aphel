package counts

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"

	"aphel/tenant"
)

const (
	lifetime = 3 * time.Second
	most     = 512
)

type counted struct {
	total  int
	stored time.Time
}

type cache struct {
	mutex   sync.Mutex
	known   map[[sha256.Size]byte]counted
	changes int
}

var caches = tenant.NewLocal(func() *cache { return &cache{known: map[[sha256.Size]byte]counted{}} })

func Changed(ctx context.Context) {
	if known, err := caches.In(ctx); err == nil {
		known.changed()
	}
}

func Of(ctx context.Context, statement string, count func() (int, error)) (int, error) {
	known, err := caches.In(ctx)
	if err != nil {
		return 0, err
	}
	return known.of(sha256.Sum256([]byte(statement)), count)
}

func (c *cache) changed() {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	clear(c.known)
	c.changes++
}

func (c *cache) of(key [sha256.Size]byte, count func() (int, error)) (int, error) {
	c.mutex.Lock()
	found, ok := c.known[key]
	seen := c.changes
	c.mutex.Unlock()
	if ok && time.Since(found.stored) < lifetime {
		return found.total, nil
	}
	total, err := count()
	if err != nil {
		return 0, err
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.changes != seen {
		return total, nil
	}
	if len(c.known) >= most {
		clear(c.known)
	}
	c.known[key] = counted{total, time.Now()}
	return total, nil
}
