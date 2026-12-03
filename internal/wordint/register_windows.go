//go:build windows

package wordint

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	hkeyCurrentUser      = 0x80000001
	keyQueryValue        = 0x0001
	keyEnumerateSubKeys  = 0x0008
	regSZ                = 1
	regExpandSZ          = 2
	regTypeDword         = 4
	regErrorNoMoreItems  = 259
	regErrorFileNotFound = 2
	envStringsBufferSize = 32767
)

var (
	modKernel32              = syscall.NewLazyDLL("kernel32.dll")
	modAdvapi32              = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW        = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW     = modAdvapi32.NewProc("RegQueryValueExW")
	procRegCloseKey          = modAdvapi32.NewProc("RegCloseKey")
	procRegEnumKeyExW        = modAdvapi32.NewProc("RegEnumKeyExW")
	procExpandEnvironmentStr = modKernel32.NewProc("ExpandEnvironmentStringsW")
)

func regClose(key uintptr) {
	if key != 0 {
		procRegCloseKey.Call(key)
	}
}

func regOpen(sub string) (uintptr, bool) {
	p, err := syscall.UTF16PtrFromString(sub)
	if err != nil {
		return 0, false
	}
	var key uintptr
	hr, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(p)), 0,
		keyQueryValue|keyEnumerateSubKeys, uintptr(unsafe.Pointer(&key)))
	runtime.KeepAlive(p)
	if comFailed(hr) || key == 0 {
		return 0, false
	}
	return key, true
}

func regEnvExpand(s string) string {
	if len(s) == 0 || !containsByte(s, '%') {
		return s
	}
	src, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return s
	}
	buf := make([]uint16, envStringsBufferSize)
	n, _, _ := procExpandEnvironmentStr.Call(uintptr(unsafe.Pointer(src)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	runtime.KeepAlive(src)
	if int32(n) <= 0 || int(n) > len(buf) {
		return s
	}
	return syscall.UTF16ToString(buf[:n])
}

func containsByte(s string, b byte) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return true
		}
	}
	return false
}

func regString(key uintptr, name string) (string, bool) {
	np, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", false
	}
	var typ uint32
	var size uint32
	hr, _, _ := procRegQueryValueExW.Call(key, uintptr(unsafe.Pointer(np)), 0,
		uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size)))
	runtime.KeepAlive(np)
	if comFailed(hr) || (typ != regSZ && typ != regExpandSZ) || size == 0 {
		return "", false
	}
	buf := make([]byte, size)
	hr, _, _ = procRegQueryValueExW.Call(key, uintptr(unsafe.Pointer(np)), 0,
		uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if comFailed(hr) {
		return "", false
	}
	u := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[0])), len(buf)/2)
	s := syscall.UTF16ToString(u)
	runtime.KeepAlive(buf)
	if typ == regExpandSZ {
		s = regEnvExpand(s)
	}
	return s, s != ""
}

func regDwordValue(key uintptr, name string) (uint32, bool) {
	np, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}
	var typ uint32
	var value uint32
	size := uint32(unsafe.Sizeof(value))
	hr, _, _ := procRegQueryValueExW.Call(key, uintptr(unsafe.Pointer(np)), 0,
		uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&size)))
	runtime.KeepAlive(np)
	if comFailed(hr) || typ != regTypeDword {
		return 0, false
	}
	return value, true
}

func regSubKeys(key uintptr) []string {
	var out []string
	buf := make([]uint16, 256)
	for i := 0; i < 512; i++ {
		size := uint32(len(buf))
		hr, _, _ := procRegEnumKeyExW.Call(key, uintptr(i), uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)), 0, 0, 0, 0)
		if uint32(hr) == regErrorNoMoreItems || comFailed(hr) {
			break
		}
		out = append(out, syscall.UTF16ToString(buf[:size]))
	}
	return out
}

func winOfficeVersions() []string {
	key, ok := regOpen(winOfficeKeyRoot)
	if !ok {
		return nil
	}
	defer regClose(key)
	var out []string
	for _, version := range regSubKeys(key) {
		if winLooksLikeOfficeVersion(version) {
			out = append(out, version)
		}
	}
	return out
}

func winOfficeRegistered() bool {
	return len(winOfficeVersions()) > 0
}

func winRegistryStartupPaths() []string {
	var out []string
	for _, version := range winOfficeVersions() {
		sub, ok := regOpen(winWordOptionsKey(version))
		if !ok {
			continue
		}
		if dir, ok := regString(sub, winStartupValueName()); ok {
			out = append(out, dir)
		}
		regClose(sub)
	}
	return out
}

func winAppDataDir() string {
	if dir := os.Getenv("APPDATA"); dir != "" {
		return dir
	}
	return filepath.Dir(os.Getenv("USERPROFILE"))
}

func winStartupDirList() []string {
	return winStartupDirs(winRegistryStartupPaths(), winAppDataDir())
}

func winMacrosBlocked() bool {
	for _, version := range winOfficeVersions() {
		sub, ok := regOpen(winOfficeKeyRoot + `\` + version + `\Word\Security`)
		if !ok {
			continue
		}
		if warn, ok := regDwordValue(sub, "VBAWarnings"); ok && warn == 4 {
			regClose(sub)
			return true
		}
		if off, ok := regDwordValue(sub, "DisableAllApplicationAddins"); ok && off == 1 {
			regClose(sub)
			return true
		}
		regClose(sub)
	}
	return false
}
