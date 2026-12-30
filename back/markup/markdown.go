package markup

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

//go:embed markup.wasm
var guestCode []byte

const maxIdle = 8

type Renderer struct {
	engine   wazero.Runtime
	compiled wazero.CompiledModule
	idle     chan api.Module
	closing  sync.Once
}

func NewRenderer(ctx context.Context) (*Renderer, error) {
	engine := wazero.NewRuntime(ctx)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, engine); err != nil {
		return nil, errors.Join(err, engine.Close(ctx))
	}
	compiled, err := engine.CompileModule(ctx, guestCode)
	if err != nil {
		return nil, errors.Join(err, engine.Close(ctx))
	}
	return &Renderer{engine: engine, compiled: compiled, idle: make(chan api.Module, maxIdle)}, nil
}

func (r *Renderer) Close(ctx context.Context) (err error) {
	r.closing.Do(func() { err = r.engine.Close(ctx) })
	return err
}

func (r *Renderer) Markdown(ctx context.Context, text, namespace string) (string, error) {
	guest, err := r.acquire(ctx)
	if err != nil {
		return "", fmt.Errorf("start markdown renderer: %w", err)
	}
	output, err := render(ctx, guest, strings.ToValidUTF8(namespace, "\ufffd"), strings.ToValidUTF8(text, "\ufffd"))
	if err != nil {
		return "", errors.Join(fmt.Errorf("render markdown: %w", err), guest.Close(ctx))
	}
	r.release(ctx, guest)
	return output, nil
}

func (r *Renderer) acquire(ctx context.Context) (api.Module, error) {
	select {
	case guest := <-r.idle:
		return guest, nil
	default:
		config := wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize")
		return r.engine.InstantiateModule(ctx, r.compiled, config)
	}
}

func (r *Renderer) release(ctx context.Context, guest api.Module) {
	select {
	case r.idle <- guest:
	default:
		guest.Close(ctx)
	}
}

func render(ctx context.Context, guest api.Module, namespace, text string) (string, error) {
	size := uint64(len(namespace) + len(text))
	allocated, err := guest.ExportedFunction("reserve").Call(ctx, size)
	if err != nil {
		return "", err
	}
	if !guest.Memory().WriteString(uint32(allocated[0]), namespace+text) {
		return "", errors.New("input out of range")
	}
	packed, err := guest.ExportedFunction("render").Call(ctx, allocated[0], size, uint64(len(namespace)))
	if err != nil {
		return "", err
	}
	pointer, length := uint32(packed[0]>>32), uint32(packed[0])
	output, ok := guest.Memory().Read(pointer, length)
	if !ok {
		return "", errors.New("output out of range")
	}
	html := string(output)
	_, err = guest.ExportedFunction("release").Call(ctx, uint64(pointer), uint64(length))
	return html, err
}
