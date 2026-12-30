package catalog

import (
	"context"
	"sync"

	"aphel/config"
	"aphel/fault"
	"aphel/plugin/wasm"
)

const codeInvalidBackend = "plugin_backend_invalid"

type backend struct {
	mutex   sync.Mutex
	plugin  *wasm.Plugin
	failure string
}

var (
	backends sync.Map
	engine   = sync.OnceValues(func() (*wasm.Runtime, error) {
		return wasm.NewRuntime(context.Background(), wasm.DiskCache(config.PluginCacheDirectory()))
	})
)

func compiled(ctx context.Context, checksum string, read func() ([]byte, error)) (*wasm.Plugin, error) {
	stored, _ := backends.LoadOrStore(checksum, &backend{})
	known := stored.(*backend)
	var code []byte
	if !known.settled() {
		var err error
		if code, err = read(); err != nil {
			return nil, err
		}
	}
	known.mutex.Lock()
	defer known.mutex.Unlock()
	if known.plugin == nil && known.failure == "" {
		if err := known.compile(context.WithoutCancel(ctx), code); err != nil {
			known.failure = err.Error()
		}
	}
	if known.failure != "" {
		return nil, fault.New(fault.Unavailable, CodeFailed, known.failure)
	}
	return known.plugin, nil
}

func (b *backend) settled() bool {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.plugin != nil || b.failure != ""
}

func (b *backend) compile(ctx context.Context, code []byte) error {
	running, err := engine()
	if err != nil {
		return err
	}
	b.plugin, err = running.Compile(ctx, code)
	return err
}

func Compile(ctx context.Context, code []byte) error {
	running, err := engine()
	if err != nil {
		return err
	}
	checked, err := running.Compile(ctx, code)
	if err != nil {
		return fault.New(fault.Validation, codeInvalidBackend, "backend.wasm is not a component of the aphel:plugin world; build it with aphel-plugin-sdk ("+err.Error()+")")
	}
	return checked.Close(ctx)
}

func failureOf(checksum string) string {
	stored, found := backends.Load(checksum)
	if !found {
		return ""
	}
	known := stored.(*backend)
	if !known.mutex.TryLock() {
		return ""
	}
	defer known.mutex.Unlock()
	return known.failure
}
