//go:build windows

package onnx

import "os"

func isolateIPCStdout() (*os.File, func()) {
	return os.Stdout, func() {}
}
