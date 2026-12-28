package cli

import (
	"context"
	"fmt"
	"io"

	"aphel/access"
	"aphel/config"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/tenancy"
	"aphel/tenant"
)

const connections = 10

type Call struct {
	App       *module.App
	Settings  config.Config
	Arguments []string
	Tenant    string
	Output    io.Writer

	closers []func() error
}

func (c *Call) Printf(format string, arguments ...any) { fmt.Fprintf(c.Output, format, arguments...) }

func (c *Call) Argument() string {
	if len(c.Arguments) == 0 {
		return ""
	}
	return c.Arguments[0]
}

func (c *Call) closing(step func() error) { c.closers = append(c.closers, step) }

func (c *Call) close() {
	for index := len(c.closers) - 1; index >= 0; index-- {
		c.closers[index]()
	}
}

func (c *Call) Control(ctx context.Context) (*tenancy.Control, error) {
	control, err := tenancy.Connect(ctx, c.Settings.Control, c.App)
	if err == nil {
		c.closing(control.Close)
	}
	return control, err
}

func (c *Call) Address(ctx context.Context) (string, error) {
	if !c.Settings.MultiTenant() {
		if c.Settings.DatabaseURL == "" {
			return "", fault.New(fault.Configuration, "", "DATABASE_URL is not configured")
		}
		return c.Settings.DatabaseURL, nil
	}
	control, err := c.Control(ctx)
	if err != nil {
		return "", err
	}
	one, err := control.Require(ctx, c.Tenant)
	if err != nil {
		return "", err
	}
	return control.Address(one)
}

func (c *Call) Open(ctx context.Context) (context.Context, *database.DB, error) {
	if c.Settings.MultiTenant() {
		control, err := c.Control(ctx)
		if err != nil {
			return nil, nil, err
		}
		one, err := control.Require(ctx, c.Tenant)
		if err != nil {
			return nil, nil, err
		}
		opened, err := control.Open(ctx, one)
		if err != nil {
			return nil, nil, err
		}
		c.closing(opened.Close)
		return c.scoped(ctx, opened.Current)
	}
	address, err := c.Address(ctx)
	if err != nil {
		return nil, nil, err
	}
	db, err := database.Open(ctx, address, connections)
	if err != nil {
		return nil, nil, err
	}
	c.closing(db.Close)
	return c.scoped(ctx, tenant.New("", db))
}

func (c *Call) On(ctx context.Context, db *database.DB) (context.Context, error) {
	current := tenant.New("", db)
	if c.Settings.MultiTenant() {
		control, err := c.Control(ctx)
		if err != nil {
			return nil, err
		}
		one, err := control.Require(ctx, c.Tenant)
		if err != nil {
			return nil, err
		}
		current.ID, current.Slug = one.ID, one.Slug
	}
	ctx, _, err := c.scoped(ctx, current)
	return ctx, err
}

func (c *Call) scoped(ctx context.Context, current *tenant.Tenant) (context.Context, *database.DB, error) {
	db, err := tenant.DB(tenant.With(ctx, current))
	return access.With(module.With(tenant.With(ctx, current), c.App), access.System()), db, err
}
