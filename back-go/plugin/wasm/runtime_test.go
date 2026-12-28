package wasm

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

type hostFunc func(ctx context.Context, function string, arguments json.RawMessage) (any, error)

func (f hostFunc) Call(ctx context.Context, function string, arguments json.RawMessage) (any, error) {
	return f(ctx, function, arguments)
}

func echoHost(_ context.Context, function string, arguments json.RawMessage) (any, error) {
	return map[string]any{"function": function, "arguments": arguments}, nil
}

func loadGuest(t testing.TB) *Plugin {
	t.Helper()
	ctx := context.Background()
	code, err := os.ReadFile("testdata/guest.wasm")
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := NewRuntime(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runtime.Close(ctx) })
	plugin, err := runtime.Compile(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	return plugin
}

func TestArgumentsReachThePluginAndTheHost(t *testing.T) {
	plugin := loadGuest(t)
	var echoed []string
	if err := plugin.Call(t.Context(), hostFunc(echoHost), time.Second, "echo", []string{"ação 🔐", ""}, &echoed); err != nil {
		t.Fatal(err)
	}
	if len(echoed) != 2 || echoed[0] != "ação 🔐" {
		t.Fatalf("got %q", echoed)
	}
	var forwarded struct {
		Function  string   `json:"function"`
		Arguments []string `json:"arguments"`
	}
	if err := plugin.Call(t.Context(), hostFunc(echoHost), time.Second, "forward", []string{"x"}, &forwarded); err != nil {
		t.Fatal(err)
	}
	if forwarded.Function != "save" || len(forwarded.Arguments) != 1 {
		t.Fatalf("got %+v", forwarded)
	}
}

func TestHostErrorsKeepTheirCode(t *testing.T) {
	plugin := loadGuest(t)
	refuse := hostFunc(func(context.Context, string, json.RawMessage) (any, error) {
		return nil, &Error{Code: "refused", Message: "no"}
	})
	var failure *Error
	if err := plugin.Call(t.Context(), refuse, time.Second, "forward", nil, nil); !errors.As(err, &failure) || failure.Code != "refused" {
		t.Fatalf("got %v", err)
	}
	cause := errors.New("database is down")
	broken := hostFunc(func(context.Context, string, json.RawMessage) (any, error) { return nil, cause })
	if err := plugin.Call(t.Context(), broken, time.Second, "forward", nil, nil); !errors.Is(err, cause) || errors.As(err, &failure) {
		t.Fatalf("an internal failure must abort the call, got %v", err)
	}
}

func TestRunawayPluginsAreStopped(t *testing.T) {
	plugin := loadGuest(t)
	start := time.Now()
	err := plugin.Call(t.Context(), hostFunc(echoHost), 50*time.Millisecond, "spin", nil, nil)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Fatalf("got %v after %s", err, time.Since(start))
	}
	for _, export := range []string{"grow", "garbage", "out-of-range"} {
		if err := plugin.Call(t.Context(), hostFunc(echoHost), 5*time.Second, export, nil, nil); err == nil || errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s: got %v", export, err)
		}
	}
	if err := plugin.Call(t.Context(), hostFunc(echoHost), time.Second, "echo", nil, nil); err != nil {
		t.Fatalf("the plugin did not recover: %v", err)
	}
}

func TestCallsRunInParallel(t *testing.T) {
	plugin := loadGuest(t)
	var group sync.WaitGroup
	for index := range 50 {
		group.Go(func() {
			var output int
			if err := plugin.Call(t.Context(), hostFunc(echoHost), 5*time.Second, "echo", index, &output); err != nil || output != index {
				t.Errorf("got %d, %v; want %d", output, err, index)
			}
		})
	}
	group.Wait()
}

func BenchmarkCall(b *testing.B) {
	plugin := loadGuest(b)
	for b.Loop() {
		if err := plugin.Call(b.Context(), hostFunc(echoHost), time.Second, "forward", "x", nil); err != nil {
			b.Fatal(err)
		}
	}
}
