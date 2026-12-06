//go:build !windows

package onnx

import (
	"fmt"

	"github.com/ebitengine/purego"
)

func openORTLibrary(path string) (uintptr, uintptr, error) {
	handle, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return 0, 0, fmt.Errorf("onnx: dlopen %s: %w", path, err)
	}
	sym, err := purego.Dlsym(handle, "OrtGetApiBase")
	if err != nil {
		return 0, 0, fmt.Errorf("onnx: dlsym OrtGetApiBase: %w", err)
	}
	return handle, sym, nil
}

func lookupORTSymbol(handle uintptr, name string) (uintptr, bool) {
	sym, err := purego.Dlsym(handle, name)
	if err != nil || sym == 0 {
		return 0, false
	}
	return sym, true
}
