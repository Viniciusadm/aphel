package catalog

import (
	"cmp"
	"context"
	"slices"

	"aphel/fault"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/plugin/wasm"
	"aphel/tenant"
)

const (
	CodeFailed      = "plugin_failed"
	CodeChanged     = "plugin_catalog_changed"
	CodeUnavailable = "plugin_catalog_unavailable"
	CodeDisabled    = "plugin_disabled"

	backendMissing = "the declared plugin backend is missing"
)

type Plugin struct {
	Key         string
	Checksum    string
	Manifest    *manifest.Manifest
	Settings    map[string]any
	InstalledBy *string
	backend     bool
}

func (p *Plugin) HasBackend() bool { return p.backend }

func (p *Plugin) Failure() string {
	if !p.backend {
		if p.Manifest.NeedsBackend() {
			return backendMissing
		}
		return ""
	}
	return failureOf(p.Checksum)
}

func (p *Plugin) Backend(ctx context.Context) (*wasm.Plugin, error) {
	if !p.backend {
		return nil, fault.New(fault.Unavailable, CodeFailed, cmp.Or(p.Failure(), "the plugin has no backend"))
	}
	return compiled(ctx, p.Checksum, func() ([]byte, error) { return p.code(ctx) })
}

func (p *Plugin) code(ctx context.Context) ([]byte, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	installed, err := store.Find(ctx, db, p.Key)
	if err != nil {
		return nil, err
	}
	if installed == nil || !installed.Enabled || installed.Checksum != p.Checksum {
		return nil, fault.New(fault.Unavailable, CodeChanged, "the plugin changed while its backend was loading")
	}
	code, err := store.Backend(ctx, db, p.Key)
	if err == nil && code == nil {
		err = fault.New(fault.Unavailable, CodeFailed, "the declared backend is missing")
	}
	return code, err
}

type Snapshot struct {
	Version uint64
	Plugins []*Plugin
}

func (s *Snapshot) Plugin(key string) *Plugin {
	at := slices.IndexFunc(s.Plugins, func(known *Plugin) bool { return known.Key == key })
	if at < 0 {
		return nil
	}
	return s.Plugins[at]
}

func (s *Snapshot) Failing() []string {
	keys := []string{}
	for _, known := range s.Plugins {
		if known.Failure() != "" {
			keys = append(keys, known.Key)
		}
	}
	return keys
}

func (s *Snapshot) Subscribers(hook, recordType string) []*Plugin {
	type subscriber struct {
		*Plugin
		priority int32
	}
	var found []subscriber
	for _, known := range s.Plugins {
		if !known.backend && known.Failure() == "" {
			continue
		}
		if priority, subscribed := known.Manifest.Subscribes(hook, recordType); subscribed {
			found = append(found, subscriber{known, priority})
		}
	}
	slices.SortStableFunc(found, func(left, right subscriber) int {
		return cmp.Or(cmp.Compare(left.priority, right.priority), cmp.Compare(left.Key, right.Key))
	})
	plugins := make([]*Plugin, len(found))
	for index, one := range found {
		plugins[index] = one.Plugin
	}
	return plugins
}

func (s *Snapshot) Consumers(event string) []*Plugin {
	return slices.DeleteFunc(slices.Clone(s.Plugins), func(known *Plugin) bool { return !known.Manifest.Consumes(event) })
}
