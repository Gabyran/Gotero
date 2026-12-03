//go:build windows

package ocr

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	roInitMultithreaded = 1
	sFalse              = 0x00000001
	rpcEChangedMode     = 0x80010106
	ePointer            = 0x80004003
)

type winrtAPI struct {
	roInitialize           uintptr
	roGetActivationFactory uintptr
	createString           uintptr
	deleteString           uintptr
	getStringRawBuffer     uintptr
}

var (
	winrtOnce sync.Once
	winrtFunc winrtAPI
	winrtErr  error
)

func winrt() (*winrtAPI, error) {
	winrtOnce.Do(func() {
		dll := syscall.NewLazyDLL("combase.dll")
		lookup := func(name string) (uintptr, error) {
			p := dll.NewProc(name)
			if err := p.Find(); err != nil {
				return 0, fmt.Errorf("ocr: %w", err)
			}
			return p.Addr(), nil
		}
		names := []struct {
			field *uintptr
			name  string
		}{
			{&winrtFunc.roInitialize, "RoInitialize"},
			{&winrtFunc.roGetActivationFactory, "RoGetActivationFactory"},
			{&winrtFunc.createString, "WindowsCreateString"},
			{&winrtFunc.deleteString, "WindowsDeleteString"},
			{&winrtFunc.getStringRawBuffer, "WindowsGetStringRawBuffer"},
		}
		for _, n := range names {
			addr, err := lookup(n.name)
			if err != nil {
				winrtErr = err
				return
			}
			*n.field = addr
		}
	})
	if winrtErr != nil {
		return nil, winrtErr
	}
	return &winrtFunc, nil
}

func callProc(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(fn, args...)
	return r
}

func failedHR(hr uintptr) bool {
	return int32(uint32(hr)) < 0
}

func hrError(what string, hr uintptr) error {
	return fmt.Errorf("ocr: %s failed (0x%08x)", what, uint32(hr))
}

func roInitialize() error {
	api, err := winrt()
	if err != nil {
		return err
	}
	hr := callProc(api.roInitialize, roInitMultithreaded)
	switch uint32(hr) {
	case 0, sFalse, rpcEChangedMode:
		return nil
	}
	return hrError("RoInitialize", hr)
}

func newHString(s string) (uintptr, error) {
	if s == "" {
		return 0, nil
	}
	api, err := winrt()
	if err != nil {
		return 0, err
	}
	buf := utf16.Encode([]rune(s))
	var h uintptr
	hr := callProc(api.createString, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&h)))
	runtime.KeepAlive(buf)
	if failedHR(hr) {
		return 0, hrError("WindowsCreateString", hr)
	}
	return h, nil
}

func deleteHString(h uintptr) {
	if h == 0 {
		return
	}
	api, err := winrt()
	if err != nil {
		return
	}
	callProc(api.deleteString, h)
}

func hstringText(h uintptr) string {
	if h == 0 {
		return ""
	}
	api, err := winrt()
	if err != nil {
		return ""
	}
	var n uint32
	p := callProc(api.getStringRawBuffer, h, uintptr(unsafe.Pointer(&n)))
	if p == 0 || n == 0 {
		return ""
	}
	return string(utf16.Decode(unsafe.Slice((*uint16)(uintptrPointer(p)), int(n))))
}

func activationFactory(class string, iid guid) (unsafe.Pointer, error) {
	api, err := winrt()
	if err != nil {
		return nil, err
	}
	h, err := newHString(class)
	if err != nil {
		return nil, err
	}
	defer deleteHString(h)
	classID := new(guid)
	*classID = iid
	var p unsafe.Pointer
	hr := callProc(api.roGetActivationFactory, h, uintptr(unsafe.Pointer(classID)), uintptr(unsafe.Pointer(&p)))
	runtime.KeepAlive(classID)
	if failedHR(hr) {
		return nil, hrError("RoGetActivationFactory "+class, hr)
	}
	if p == nil {
		return nil, fmt.Errorf("ocr: %s is not available", class)
	}
	return p, nil
}

func uintptrPointer(v uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&v))
}

func winrtCall(this unsafe.Pointer, index int, args ...uintptr) uintptr {
	if this == nil {
		return ePointer
	}
	vtbl := *(*unsafe.Pointer)(this)
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(index)*unsafe.Sizeof(uintptr(0))))
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, uintptr(this))
	all = append(all, args...)
	r := callProc(fn, all...)
	runtime.KeepAlive(this)
	return r
}

func winrtRelease(p unsafe.Pointer) {
	if p == nil {
		return
	}
	winrtCall(p, slotRelease)
}
