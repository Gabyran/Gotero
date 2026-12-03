//go:build !windows

package app

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/datadir"
	"gotero/internal/instance"
)

func TestSingleInstanceUnixAcquireForwardAndRelease(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv(datadir.EnvConfig, cfgDir)

	origArgs := append([]string(nil), os.Args...)
	t.Cleanup(func() { os.Args = origArgs })

	a1 := &App{dir: t.TempDir()}
	t.Cleanup(a1.releaseSingleInstance)
	if !a1.acquireSingleInstance() {
		t.Fatal("first instance failed to acquire single-instance lock")
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "gotero.lock")); err != nil {
		t.Fatalf("expected gotero.lock in %s: %v", cfgDir, err)
	}

	os.Args = []string{"gotero", "/tmp/sample.csl"}
	a2 := &App{dir: t.TempDir()}
	t.Cleanup(a2.releaseSingleInstance)
	if a2.acquireSingleInstance() {
		t.Fatal("second instance should fail to acquire lock while first holds it")
	}

	msgs := instance.Pop(a1.incomingDir())
	if len(msgs) != 1 || len(msgs[0]) != 1 || msgs[0][0] != "/tmp/sample.csl" {
		t.Fatalf("unexpected forwarded args in incomingDir: %#v", msgs)
	}

	a1.releaseSingleInstance()

	a3 := &App{dir: t.TempDir()}
	t.Cleanup(a3.releaseSingleInstance)
	if !a3.acquireSingleInstance() {
		t.Fatal("expected lock to be acquirable after first instance released")
	}
}

func TestSingleInstanceUnixDirFixedIsolation(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv(datadir.EnvConfig, cfgDir)

	a1 := &App{dir: t.TempDir()}
	t.Cleanup(a1.releaseSingleInstance)
	if !a1.acquireSingleInstance() {
		t.Fatal("primary instance failed to acquire lock")
	}

	// dirFixed isolates lock into a2.dir instead of contending on GOTERO_CONFIG/gotero.lock.
	a2 := &App{dir: t.TempDir(), dirFixed: true}
	t.Cleanup(a2.releaseSingleInstance)
	if !a2.acquireSingleInstance() {
		t.Fatal("dirFixed instance with distinct dir should not collide with primary lock")
	}

	// dirFixed with empty dir skips locking cleanly.
	a3 := &App{dirFixed: true}
	t.Cleanup(a3.releaseSingleInstance)
	if !a3.acquireSingleInstance() {
		t.Fatal("dirFixed instance with empty dir should return true")
	}
}

func TestSingleInstanceUnixUnconfiguredTestIsolation(t *testing.T) {
	t.Setenv(datadir.EnvConfig, "")
	a := &App{dir: t.TempDir()}
	t.Cleanup(a.releaseSingleInstance)
	if !a.acquireSingleInstance() {
		t.Fatal("unit test without GOTERO_CONFIG should not contend on user ConfigDir")
	}
}

func TestSingleInstanceUnixWatchAndStop(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv(datadir.EnvConfig, cfgDir)

	a := &App{dir: t.TempDir()}
	t.Cleanup(a.releaseSingleInstance)
	if !a.acquireSingleInstance() {
		t.Fatal("acquireSingleInstance failed")
	}

	var drained atomic.Int32
	done := make(chan [][]string, 1)
	a.startSingleInstanceWatchWith(10*time.Millisecond, func() {
		if msgs := instance.Pop(a.incomingDir()); len(msgs) > 0 {
			if drained.Add(1) == 1 {
				done <- msgs
			}
		}
	})

	if err := instance.Push(a.incomingDir(), []string{"/tmp/watch.csl"}); err != nil {
		t.Fatal(err)
	}

	select {
	case msgs := <-done:
		if len(msgs) != 1 || msgs[0][0] != "/tmp/watch.csl" {
			t.Fatalf("unexpected watched args: %#v", msgs)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for single-instance watcher to drain incomingDir")
	}

	a.releaseSingleInstance()
}
