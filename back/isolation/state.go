package isolation

import (
	"context"
	"io"
	"strings"
	"sync/atomic"

	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/organization"
	"aphel/tenant"
)

const markerFile = "tenancy-check/marker"

var probe = tenant.NewLocal(func() *atomic.Uint64 { return &atomic.Uint64{} })

func currentDatabase(ctx context.Context) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := database.First(ctx, db, database.Value[string], "SELECT DATABASE()")
	if err != nil {
		return "", err
	}
	return *found, nil
}

func (c *check) databases(ctx context.Context) (string, error) {
	first, err := currentDatabase(c.first.in(ctx))
	if err != nil {
		return "", err
	}
	second, err := currentDatabase(c.second.in(ctx))
	if err != nil {
		return "", err
	}
	if first != c.first.tenant.Database || second != c.second.tenant.Database {
		return broken("tenant A reached %q and tenant B reached %q", first, second)
	}
	return first + " and " + second, nil
}

func (c *check) outside(ctx context.Context) (string, error) {
	if _, err := tenant.DB(ctx); err == nil {
		return broken("a database answered outside a tenant scope")
	}
	if _, err := probe.In(ctx); err == nil {
		return broken("tenant-local state answered outside a tenant scope")
	}
	if _, err := organization.Storage(ctx); err == nil {
		return broken("file storage answered outside a tenant scope")
	}
	return "runtime state, tenant-local state and file storage refuse", nil
}

func (c *check) localState(ctx context.Context) (string, error) {
	written, err := probe.In(c.first.in(ctx))
	if err != nil {
		return "", err
	}
	written.Store(7)
	seen, err := probe.In(c.second.in(ctx))
	if err != nil {
		return broken("tenant-local state is unavailable inside a scope")
	}
	if value := seen.Load(); value != 0 {
		return broken("B saw %d written by A", value)
	}
	return "a value written by A is not visible to B", nil
}

func (c *check) enabled(ctx context.Context) (bool, error) {
	app, err := module.From(ctx)
	if err != nil {
		return false, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return false, err
	}
	return state.Enabled(c.module), nil
}

func (c *check) modules(ctx context.Context) (string, error) {
	if c.module == "" {
		return "skipped: this build has no optional module without dependencies", nil
	}
	first, err := c.enabled(c.first.in(ctx))
	if err != nil {
		return "", err
	}
	second, err := c.enabled(c.second.in(ctx))
	if err != nil {
		return "", err
	}
	if !first || second {
		return broken("`%s` enabled in A: %t, in B: %t", c.module, first, second)
	}
	return "`" + c.module + "` is enabled in A only", nil
}

func writeFile(ctx context.Context, content string) error {
	files, err := organization.Storage(ctx)
	if err != nil {
		return err
	}
	return files.Put(ctx, markerFile, strings.NewReader(content), int64(len(content)))
}

func readFile(ctx context.Context) (content string, found bool, err error) {
	files, err := organization.Storage(ctx)
	if err != nil {
		return "", false, err
	}
	opened, err := files.Open(ctx, markerFile)
	if err != nil {
		if fault.From(err).Kind == fault.NotFound {
			return "", false, nil
		}
		return "", false, err
	}
	defer opened.Close()
	read, err := io.ReadAll(opened)
	return string(read), true, err
}

func (c *check) files(ctx context.Context) (string, error) {
	first, second := c.first.in(ctx), c.second.in(ctx)
	if err := writeFile(first, "tenant a"); err != nil {
		return "", err
	}
	content, found, err := readFile(second)
	if err != nil {
		return "", err
	}
	if found {
		return broken("B read %d bytes stored by A under the same key", len(content))
	}
	if err := writeFile(second, "tenant b"); err != nil {
		return "", err
	}
	content, found, err = readFile(first)
	switch {
	case err != nil:
		return "", err
	case !found:
		return broken("A lost its own file")
	case content != "tenant a":
		return broken("A read the file stored by B under the same key")
	}
	return "the same key holds a different file per tenant", nil
}

func (c *check) events(ctx context.Context) (string, error) {
	count := func(ctx context.Context) (int, error) {
		db, err := tenant.DB(ctx)
		if err != nil {
			return 0, err
		}
		found, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM domain_events WHERE record_id = ?", c.teamID)
		if err != nil {
			return 0, err
		}
		return *found, nil
	}
	first, err := count(c.first.in(ctx))
	if err != nil {
		return "", err
	}
	second, err := count(c.second.in(ctx))
	switch {
	case err != nil:
		return "", err
	case first == 0:
		return broken("A holds no event about the team it created")
	case second > 0:
		return broken("B holds %d events about A's team", second)
	}
	return "A holds events about its team, B holds none", nil
}
