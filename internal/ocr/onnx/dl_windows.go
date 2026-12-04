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
