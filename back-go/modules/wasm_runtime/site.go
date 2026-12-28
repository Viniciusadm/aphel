package wasm_runtime

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"

	"aphel/contracts/site"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/pages"
	"aphel/modules/wasm_runtime/store"
	"aphel/sitepack"
	"aphel/tenant"
)

type builtSites struct {
	sync.Mutex
	version *uint64
	bundles []site.Bundle
}

var sites = tenant.NewLocal(func() *builtSites { return &builtSites{} })

type siteContent struct{}

var _ site.Content = siteContent{}

func (siteContent) Bundles(ctx context.Context) ([]site.Bundle, error) {
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	known, err := tenant.Hold(ctx, sites, func(built *builtSites) bool { return built.version != nil && *built.version == current.Version })
	if err != nil {
		return nil, err
	}
	defer known.Unlock()
	if known.version != nil && *known.version == current.Version {
		return slices.Clone(known.bundles), nil
	}
	bundles, err := buildSites(ctx, current)
	if err != nil {
		return nil, err
	}
	known.version, known.bundles = &current.Version, bundles
	return slices.Clone(bundles), nil
}

func buildSites(ctx context.Context, current *catalog.Snapshot) ([]site.Bundle, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	bundles := []site.Bundle{}
	for _, plugin := range current.Plugins {
		if plugin.Manifest.Site == nil {
			continue
		}
		files, err := store.FilesUnder(ctx, db, plugin.Key, pages.Folder)
		if err != nil {
			return nil, err
		}
		built, problems := pages.Bundle(plugin.Manifest, strconv.FormatUint(current.Version, 10), files)
		if len(problems) > 0 {
			slog.WarnContext(ctx, "the plugin site pages are invalid", "plugin", plugin.Key, "problems", problems)
			continue
		}
		bundles = append(bundles, *built)
	}
	return bundles, nil
}

func siteFile(ctx context.Context, owner, path string, themed bool) (*site.Asset, error) {
	plugin, err := catalog.Enabled(ctx, owner)
	if err != nil || plugin == nil || plugin.Manifest.Site == nil || themed && plugin.Manifest.Site.Theme == nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	file, err := store.File(ctx, db, owner, path)
	if err != nil || file == nil {
		return nil, err
	}
	return &site.Asset{Type: file.ContentType, Content: file.Content}, nil
}

func (siteContent) Asset(ctx context.Context, owner, path string) (*site.Asset, error) {
	wanted := site.ThemeAssets + "/" + strings.TrimLeft(path, "/")
	if slices.ContainsFunc(strings.Split(wanted, "/"), func(part string) bool { return part == "" || part == "." || part == ".." }) {
		return nil, nil
	}
	return siteFile(ctx, owner, wanted, true)
}

func (siteContent) Island(ctx context.Context, owner, name string) ([]byte, error) {
	if !sitepack.ValidIsland(name) {
		return nil, nil
	}
	found, err := siteFile(ctx, owner, site.Islands+"/"+name+".js", false)
	if err != nil || found == nil {
		return nil, err
	}
	return found.Content, nil
}
