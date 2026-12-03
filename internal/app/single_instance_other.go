//go:build !windows

package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"gotero/internal/datadir"
)

type unixSingleInstance struct {
	file   *os.File
	path   string
	stopCh chan struct{}
	doneCh chan struct{}
}

var (
	unixInstanceMu    sync.Mutex
	unixInstances     = map[*App]*unixSingleInstance{}
	unixWatchInterval = time.Second
)

func (a *App) singleInstanceLockPath() (string, bool) {
	cfgOverride := strings.TrimSpace(os.Getenv(datadir.EnvConfig)) != ""
	if testing.Testing() && !cfgOverride && !a.dirFixed {
		return "", false
	}
	if a.dirFixed {
		if strings.TrimSpace(a.dir) == "" {
			return "", false
		}
		return filepath.Join(a.dir, "gotero.lock"), true
	}
	cfgDir := strings.TrimSpace(datadir.ConfigDir())
	if cfgDir == "" {
		return "", false
	}
	return filepath.Join(cfgDir, "gotero.lock"), true
}

func (a *App) acquireSingleInstance() bool {
	if a == nil {
		return true
	}
	a.dbg.setDataDir(a.dir)

	unixInstanceMu.Lock()
	if st := unixInstances[a]; st != nil && st.file != nil {
		unixInstanceMu.Unlock()
		return true
	}
	unixInstanceMu.Unlock()

	lockPath, ok := a.singleInstanceLockPath()
	if !ok {
		return true
	}
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return true
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return true
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			a.forwardToRunning()
			return false
		}
		return true
	}

	_ = f.Truncate(0)
	_, _ = f.Seek(0, 0)
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())

	unixInstanceMu.Lock()
	st := unixInstances[a]
	if st == nil {
		st = &unixSingleInstance{}
		unixInstances[a] = st
	}
	st.file = f
	st.path = lockPath
	unixInstanceMu.Unlock()
	return true
}

func (a *App) releaseSingleInstance() {
	if a == nil {
		return
	}
	a.stopSingleInstanceWatch()

	unixInstanceMu.Lock()
	st := unixInstances[a]
	delete(unixInstances, a)
	unixInstanceMu.Unlock()

	if st != nil && st.file != nil {
		_ = syscall.Flock(int(st.file.Fd()), syscall.LOCK_UN)
		_ = st.file.Close()
	}
}

func (a *App) startSingleInstanceWatch() {
	if a == nil {
		return
	}
	a.dbg.setDataDir(a.dir)
	a.startSingleInstanceWatchWith(unixWatchInterval, func() {
		if a.win == nil {
			return
		}
		a.win.Update(func() { a.drainIncoming() })
	})
}

func (a *App) startSingleInstanceWatchWith(interval time.Duration, tickFn func()) {
	if a == nil || tickFn == nil {
		return
	}
	if interval <= 0 {
		interval = time.Second
	}
	unixInstanceMu.Lock()
	st := unixInstances[a]
	if st == nil {
		st = &unixSingleInstance{}
		unixInstances[a] = st
	}
	if st.stopCh != nil {
		unixInstanceMu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	st.stopCh = stopCh
	st.doneCh = doneCh
	unixInstanceMu.Unlock()

	go func() {
		defer close(doneCh)
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-t.C:
				tickFn()
			}
		}
	}()
}

func (a *App) stopSingleInstanceWatch() {
	if a == nil {
		return
	}
	unixInstanceMu.Lock()
	st := unixInstances[a]
	if st == nil || st.stopCh == nil {
		unixInstanceMu.Unlock()
		return
	}
	stopCh := st.stopCh
	doneCh := st.doneCh
	st.stopCh = nil
	st.doneCh = nil
	unixInstanceMu.Unlock()

	close(stopCh)
	if doneCh != nil {
		<-doneCh
	}
}
