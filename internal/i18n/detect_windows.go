//go:build windows

package i18n

import (
	"sync"
	"syscall"
	"unsafe"
)

const localeNameMaxLength = 85

var (
	windowsLocaleOnce            sync.Once
	windowsLocaleVal             string
	kernel32LocaleDLL            = syscall.NewLazyDLL("kernel32.dll")
	procGetUserDefaultLocaleName = kernel32LocaleDLL.NewProc("GetUserDefaultLocaleName")
)

func detectPlatformLocale() string {
	windowsLocaleOnce.Do(func() {
		if err := procGetUserDefaultLocaleName.Find(); err != nil {
			return
		}
		buf := make([]uint16, localeNameMaxLength)
		n, _, _ := procGetUserDefaultLocaleName.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
		)
		if n == 0 {
			return
		}
		windowsLocaleVal = syscall.UTF16ToString(buf)
	})
	return windowsLocaleVal
}
