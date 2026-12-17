//go:build windows

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	winEventModifyState = 0x0002
	winWaitInfinite     = 0xFFFFFFFF
)

var (
	kernel32Mutex           = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutex         = kernel32Mutex.NewProc("CreateMutexW")
	procCreateEvent         = kernel32Mutex.NewProc("CreateEventW")
	procOpenEvent           = kernel32Mutex.NewProc("OpenEventW")
	procSetEvent            = kernel32Mutex.NewProc("SetEvent")
	procWaitForSingleObject = kernel32Mutex.NewProc("WaitForSingleObject")
	procCloseHandle         = kernel32Mutex.NewProc("CloseHandle")

	singleInstanceMu        sync.Mutex
	singleInstanceMutex     uintptr
	singleInstanceWakeEvent uintptr
	singleInstanceStopping  atomic.Bool
	singleInstanceStopCh    chan struct{}
	singleInstanceDoneCh    chan struct{}
)

func singleInstanceHash(dir string) string {
	sum := sha256.Sum256([]byte(dir))
	return hex.EncodeToString(sum[:8])
}

func singleInstanceWakeName(dir string) string {
	return fmt.Sprintf("Local\\gotero-wake-%s", singleInstanceHash(dir))
}

func signalSingleInstanceWake(dir string) {
	ptr, err := syscall.UTF16PtrFromString(singleInstanceWakeName(dir))
	if err != nil {
		return
	}
	ev, _, _ := procOpenEvent.Call(winEventModifyState, 0, uintptr(unsafe.Pointer(ptr)))
	if ev == 0 {
		return
	}
	procSetEvent.Call(ev)
	procCloseHandle.Call(ev)
}

func (a *App) acquireSingleInstance() bool {
	a.dbg.setDataDir(a.dir)
	name := fmt.Sprintf("Local\\gotero-%s", singleInstanceHash(a.dir))
	ptr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return true
	}
	h, _, callErr := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(ptr)))
	if h == 0 {
		return true
	}
	if errno, ok := callErr.(syscall.Errno); ok && errno == syscall.ERROR_ALREADY_EXISTS {
		procCloseHandle.Call(h)
		a.forwardToRunning()
		signalSingleInstanceWake(a.dir)
		return false
	}
	var wakeEv uintptr
	if wptr, werr := syscall.UTF16PtrFromString(singleInstanceWakeName(a.dir)); werr == nil {
		wakeEv, _, _ = procCreateEvent.Call(0, 0, 0, uintptr(unsafe.Pointer(wptr)))
	}
	singleInstanceMu.Lock()
	singleInstanceMutex = h
	singleInstanceWakeEvent = wakeEv
	singleInstanceStopping.Store(false)
	singleInstanceMu.Unlock()
	return true
}

func (a *App) releaseSingleInstance() {
	singleInstanceMu.Lock()
	h := singleInstanceMutex
	ev := singleInstanceWakeEvent
	stopCh := singleInstanceStopCh
	doneCh := singleInstanceDoneCh
	singleInstanceMutex = 0
	singleInstanceWakeEvent = 0
	singleInstanceStopCh = nil
	singleInstanceDoneCh = nil
	singleInstanceStopping.Store(true)
	singleInstanceMu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	if ev != 0 {
		procSetEvent.Call(ev)
	}
	if doneCh != nil {
		<-doneCh
	}
	if ev != 0 {
		procCloseHandle.Call(ev)
	}
	if h != 0 {
		procCloseHandle.Call(h)
	}
}

func (a *App) startSingleInstanceWatch() {
	a.dbg.setDataDir(a.dir)
	singleInstanceMu.Lock()
	if singleInstanceDoneCh != nil {
		singleInstanceMu.Unlock()
		return
	}
	ev := singleInstanceWakeEvent
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	singleInstanceStopCh = stopCh
	singleInstanceDoneCh = doneCh
	singleInstanceMu.Unlock()

	go func() {
		defer close(doneCh)
		a.pollIncoming()
		if ev != 0 {
			for {
				procWaitForSingleObject.Call(ev, winWaitInfinite)
				if singleInstanceStopping.Load() {
					return
				}
				a.pollIncoming()
			}
		}
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-t.C:
				a.pollIncoming()
			}
		}
	}()
}
