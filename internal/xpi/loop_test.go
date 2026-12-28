package xpi

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/dop251/goja"
)

const loopBootstrap = `function install(){} function startup(){} function shutdown(){} function uninstall(){}`

func startLoopPlugin(t *testing.T) *Plugin {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "p.xpi")
	writeXPI(t, path, "loop@test", "Loop", loopBootstrap)
	p, err := Open(path, newMemLibrary(), filepath.Join(dir, "prefs", "p.json"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(p.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.Startup(ctx); err != nil {
		t.Fatalf("Startup: %v", err)
	}
	return p
}

func evalString(t *testing.T, p *Plugin, code string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	v, err := p.postValue(ctx, func() (any, error) {
		r, err := p.rt.RunString(code)
		if err != nil {
			return nil, err
		}
		return r.String(), nil
	})
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	return v.(string)
}

func waitGlobal(t *testing.T, p *Plugin, name, want string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	last := ""
	for time.Now().Before(deadline) {
		last = evalString(t, p, "String(globalThis."+name+")")
		if last == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s = %q, want %q", name, last, want)
}

func TestTimerFiresAfterStartup(t *testing.T) {
	p := startLoopPlugin(t)
	evalString(t, p, `setTimeout(function(){globalThis.fired="yes"},5);"ok"`)
	waitGlobal(t, p, "fired", "yes")
}

func TestAsyncResolvesAndRunsThen(t *testing.T) {
	p := startLoopPlugin(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := p.postValue(ctx, func() (any, error) {
		p.rt.Set("okCall", p.async(func() (any, error) { return "value", nil }))
		p.rt.Set("badCall", p.async(func() (any, error) { return nil, errors.New("boom") }))
		_, err := p.rt.RunString(`
			okCall.then(function(v){globalThis.got=v});
			badCall.catch(function(e){globalThis.failed=e.message});
		`)
		return nil, err
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	waitGlobal(t, p, "got", "value")
	waitGlobal(t, p, "failed", "boom")
}

func TestStartupAwaitsAsyncWork(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.xpi")
	writeXPI(t, path, "await@test", "Await", `function install(){} function shutdown(){} function uninstall(){}
		function startup(){ return slowCall().then(function(v){globalThis.done=v}); }`)
	p, err := Open(path, newMemLibrary(), "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(p.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := p.postCtx(ctx, func() error {
		p.rt.Set("slowCall", func() goja.Value {
			return p.async(func() (any, error) {
				time.Sleep(20 * time.Millisecond)
				return "finished", nil
			})
		})
		return nil
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := p.Startup(ctx); err != nil {
		t.Fatalf("Startup: %v", err)
	}
	if got := evalString(t, p, "String(globalThis.done)"); got != "finished" {
		t.Fatalf("done = %q", got)
	}
}

func TestShimInternalsHidden(t *testing.T) {
	p := startLoopPlugin(t)
	if got := evalString(t, p, `typeof __host + "," + typeof __xpiInternals`); got != "undefined,undefined" {
		t.Fatalf("got %q", got)
	}
}
