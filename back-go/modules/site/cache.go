package site

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"slices"
	"sync"
	"time"

	"aphel/tenant"
)

const (
	everyTag      = "*"
	checkEvery    = time.Second
	entryLifetime = 10 * time.Minute
	liveLifetime  = time.Minute
	largestCache  = 32 << 20
	mostTags      = 1000
)

type cachedPage struct {
	html string
	etag string
	csp  string
}

type cacheEntry struct {
	page   *cachedPage
	tags   []string
	expiry time.Time
}

type pageCache struct {
	lock    sync.Mutex
	entries map[string]*cacheEntry
	order   []string
	bytes   int
	last    *uint64
	checked time.Time
}

var pages = tenant.NewLocal(func() *pageCache { return &pageCache{entries: map[string]*cacheEntry{}} })

func recordTag(kind, id string) string { return "record:" + kind + ":" + id }

func entityTag(kind string) string { return "entity:" + kind }

func (c *pageCache) remove(key string) {
	if entry, known := c.entries[key]; known {
		c.bytes -= len(entry.page.html)
		delete(c.entries, key)
	}
}

func (c *pageCache) purge(tag string) {
	if tag == everyTag {
		c.entries, c.order, c.bytes = map[string]*cacheEntry{}, nil, 0
		return
	}
	for key, entry := range c.entries {
		if slices.Contains(entry.tags, tag) {
			c.remove(key)
		}
	}
}

func (c *pageCache) put(key string, entry *cacheEntry) {
	c.remove(key)
	c.order = append(slices.DeleteFunc(c.order, func(known string) bool { return known == key }), key)
	c.entries[key] = entry
	c.bytes += len(entry.page.html)
	for c.bytes > largestCache && len(c.order) > 0 {
		c.remove(c.order[0])
		c.order = c.order[1:]
	}
}

func (c *pageCache) apply(found []invalidation) {
	if len(found) == mostTags {
		c.purge(everyTag)
	}
	for _, one := range found {
		c.purge(one.tag)
		c.last = &one.id
	}
}

func newPage(html, csp string) *cachedPage {
	digest := sha256.Sum256([]byte(html))
	return &cachedPage{html: html, etag: `"` + hex.EncodeToString(digest[:12]) + `"`, csp: csp}
}

func syncPages(ctx context.Context) {
	if err := refreshPages(ctx); err != nil {
		slog.WarnContext(ctx, "could not read the site cache invalidations", "error", err)
		forgetPages(ctx)
	}
}

func refreshPages(ctx context.Context) error {
	cache, err := pages.In(ctx)
	if err != nil {
		return err
	}
	cache.lock.Lock()
	last, fresh := cache.last, time.Since(cache.checked) < checkEvery
	cache.lock.Unlock()
	if fresh {
		return nil
	}
	var found []invalidation
	if last == nil {
		if last, err = newestInvalidation(ctx); err != nil {
			return err
		}
	} else if found, err = invalidationsAfter(ctx, *last, mostTags); err != nil {
		return err
	}
	cache.lock.Lock()
	defer cache.lock.Unlock()
	cache.last, cache.checked = last, time.Now()
	cache.apply(found)
	return nil
}

func cachedAt(ctx context.Context, key string) *cachedPage {
	cache, err := pages.In(ctx)
	if err != nil {
		return nil
	}
	cache.lock.Lock()
	defer cache.lock.Unlock()
	entry := cache.entries[key]
	if entry == nil {
		return nil
	}
	if time.Now().After(entry.expiry) {
		cache.remove(key)
		return nil
	}
	return entry.page
}

func keepPage(ctx context.Context, key string, page *cachedPage, tags []string, lifetime time.Duration) {
	cache, err := pages.In(ctx)
	if err != nil {
		return
	}
	cache.lock.Lock()
	defer cache.lock.Unlock()
	cache.put(key, &cacheEntry{page: page, tags: tags, expiry: time.Now().Add(lifetime)})
}

func forgetPages(ctx context.Context) {
	if cache, err := pages.In(ctx); err == nil {
		cache.lock.Lock()
		cache.purge(everyTag)
		cache.lock.Unlock()
	}
}
