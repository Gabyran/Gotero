//go:build windows

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32Mutex       = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutex     = kernel32Mutex.NewProc("CreateMutexW")
	procCloseHandle     = kernel32Mutex.NewProc("CloseHandle")
	singleInstanceMutex uintptr
)

func (a *App) acquireSingleInstance() bool {
	a.dbg.setDataDir(a.dir)
	sum := sha256.Sum256([]byte(a.dir))
	name := fmt.Sprintf("Local\\gotero-%s", hex.EncodeToString(sum[:8]))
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
		return false
	}
	singleInstanceMutex = h
	return true
}

func (a *App) releaseSingleInstance() {
	if singleInstanceMutex != 0 {
		procCloseHandle.Call(singleInstanceMutex)
		singleInstanceMutex = 0
	}
}

func (a *App) startSingleInstanceWatch() {
	a.dbg.setDataDir(a.dir)
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for range t.C {
			if a.win == nil {
				continue
			}
			a.win.Update(func() { a.drainIncoming() })
		}
	}()
}
