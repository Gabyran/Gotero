//go:build windows

package onnx

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func openORTLibrary(path string) (uintptr, uintptr, error) {
	h, err := windows.LoadLibrary(path)
	if err != nil {
		return 0, 0, fmt.Errorf("onnx: load %s: %w", path, err)
	}
	sym, err := windows.GetProcAddress(h, "OrtGetApiBase")
	if err != nil {
		_ = windows.FreeLibrary(h)
		return 0, 0, fmt.Errorf("onnx: GetProcAddress OrtGetApiBase: %w", err)
	}
	return uintptr(h), sym, nil
}

func lookupORTSymbol(handle uintptr, name string) (uintptr, bool) {
	sym, err := windows.GetProcAddress(windows.Handle(handle), name)
	if err != nil || sym == 0 {
		return 0, false
	}
	return sym, true
}
