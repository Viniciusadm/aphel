package sitepack

import (
	"context"
	"slices"

	"aphel/contracts/site"
	"aphel/version"
	"aphel/webapp"
)

type coreIslands struct {
	owner string
	names []string
}

func CoreIslands(owner string, names ...string) site.Content { return &coreIslands{owner, names} }

func (c *coreIslands) Bundles(context.Context) ([]site.Bundle, error) {
	return []site.Bundle{{Owner: c.owner, Revision: version.Current, Islands: c.names}}, nil
}

func (c *coreIslands) Asset(context.Context, string, string) (*site.Asset, error) { return nil, nil }

func (c *coreIslands) Island(_ context.Context, owner, name string) ([]byte, error) {
	if owner != c.owner || !slices.Contains(c.names, name) {
		return nil, nil
	}
	script, found := webapp.Island(owner, name)
	if !found {
		return nil, nil
	}
	return []byte(script), nil
}
