package wasm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

const (
	hostModule  = "aphel"
	hostCall    = "host_call"
	guestAlloc  = "aphel_alloc"
	guestCall   = "aphel_call"
	guestInit   = "_initialize"
	pageBytes   = 64 << 10
	memoryPages = 64 << 20 / pageBytes
)

type Host interface {
	Call(ctx context.Context, function string, arguments json.RawMessage) (any, error)
}

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type Error struct {
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Status  *uint16      `json:"status"`
	Fields  []FieldError `json:"fields"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

type Runtime struct {
	engine wazero.Runtime
}

type Plugin struct {
	engine   wazero.Runtime
	compiled wazero.CompiledModule
}

type hostKey struct{}

func NewRuntime(ctx context.Context, cache wazero.CompilationCache) (*Runtime, error) {
	config := wazero.NewRuntimeConfig().WithCloseOnContextDone(true).WithMemoryLimitPages(memoryPages)
	if cache != nil {
		config = config.WithCompilationCache(cache)
	}
	engine := wazero.NewRuntimeWithConfig(ctx, config)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, engine); err != nil {
		return nil, errors.Join(err, engine.Close(ctx))
	}
	_, err := engine.NewHostModuleBuilder(hostModule).NewFunctionBuilder().
		WithFunc(serveHostCall).Export(hostCall).Instantiate(ctx)
	if err != nil {
		return nil, errors.Join(err, engine.Close(ctx))
	}
	return &Runtime{engine: engine}, nil
}

func (r *Runtime) Close(ctx context.Context) error { return r.engine.Close(ctx) }

func (r *Runtime) Compile(ctx context.Context, code []byte) (*Plugin, error) {
	compiled, err := r.engine.CompileModule(experimental.WithCompilationWorkers(ctx, runtime.GOMAXPROCS(0)), code)
	if err != nil {
		return nil, fmt.Errorf("compile plugin: %w", err)
	}
	exports := compiled.ExportedFunctions()
	for _, name := range []string{guestAlloc, guestCall} {
		if exports[name] == nil {
			return nil, errors.Join(fmt.Errorf("plugin does not export %s", name), compiled.Close(ctx))
		}
	}
	return &Plugin{engine: r.engine, compiled: compiled}, nil
}

func (p *Plugin) Close(ctx context.Context) error { return p.compiled.Close(ctx) }

func (p *Plugin) Call(ctx context.Context, host Host, timeout time.Duration, export string, arguments, result any) error {
	input, err := json.Marshal(arguments)
	if err != nil {
		return fmt.Errorf("encode %s: %w", export, err)
	}
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, hostKey{}, host), timeout)
	defer cancel()

	config := wazero.NewModuleConfig().WithName("").WithStartFunctions(guestInit).
		WithSysWalltime().WithSysNanotime().WithRandSource(randomSource{})
	guest, err := p.engine.InstantiateModule(ctx, p.compiled, config)
	if err != nil {
		return guestFailure(ctx, export, err)
	}
	defer guest.Close(context.WithoutCancel(ctx))

	name, err := send(ctx, guest, []byte(export))
	if err != nil {
		return guestFailure(ctx, export, err)
	}
	body, err := send(ctx, guest, input)
	if err != nil {
		return guestFailure(ctx, export, err)
	}
	output, err := guest.ExportedFunction(guestCall).Call(ctx, name, body)
	if err != nil {
		return guestFailure(ctx, export, err)
	}
	reply, err := receive(guest, output[0])
	if err != nil {
		return err
	}
	return decodeReply(export, reply, result)
}

func decodeReply(export string, raw []byte, result any) error {
	var reply struct {
		OK  json.RawMessage `json:"ok"`
		Err *Error          `json:"err"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return fmt.Errorf("decode %s: %w", export, err)
	}
	if reply.Err != nil {
		return reply.Err
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(reply.OK, result); err != nil {
		return fmt.Errorf("decode %s: %w", export, err)
	}
	return nil
}

func guestFailure(ctx context.Context, export string, err error) error {
	if cause := ctx.Err(); cause != nil {
		return fmt.Errorf("plugin stopped in %s: %w", export, cause)
	}
	return fmt.Errorf("plugin failed in %s: %w", export, err)
}

func serveHostCall(ctx context.Context, guest api.Module, nameAt, nameLen, inputAt, inputLen uint32) uint64 {
	name, ok := guest.Memory().Read(nameAt, nameLen)
	if !ok {
		panic("plugin passed an invalid function name")
	}
	input, ok := guest.Memory().Read(inputAt, inputLen)
	if !ok {
		panic("plugin passed invalid arguments")
	}
	host := ctx.Value(hostKey{}).(Host)
	reply, err := encodeReply(host.Call(ctx, string(name), append(json.RawMessage(nil), input...)))
	if err != nil {
		panic(err)
	}
	packed, err := send(ctx, guest, reply)
	if err != nil {
		panic(err)
	}
	return packed
}

func encodeReply(value any, err error) ([]byte, error) {
	if err == nil {
		return json.Marshal(map[string]any{"ok": value})
	}
	var failure *Error
	if !errors.As(err, &failure) {
		return nil, err
	}
	reply := *failure
	if reply.Fields == nil {
		reply.Fields = []FieldError{}
	}
	return json.Marshal(map[string]any{"err": reply})
}

func send(ctx context.Context, guest api.Module, data []byte) (uint64, error) {
	output, err := guest.ExportedFunction(guestAlloc).Call(ctx, uint64(len(data)))
	if err != nil {
		return 0, err
	}
	pointer := uint32(output[0])
	if !guest.Memory().Write(pointer, data) {
		return 0, errors.New("plugin allocated memory out of range")
	}
	return uint64(pointer)<<32 | uint64(len(data)), nil
}

func receive(guest api.Module, packed uint64) ([]byte, error) {
	data, ok := guest.Memory().Read(uint32(packed>>32), uint32(packed))
	if !ok {
		return nil, errors.New("plugin returned memory out of range")
	}
	return append([]byte(nil), data...), nil
}
