//go:build !windows

package onnx

import (
	"os"

	"golang.org/x/sys/unix"
)

func isolateIPCStdout() (*os.File, func()) {
	fd, err := unix.Dup(1)
	if err != nil {
		return os.Stdout, func() {}
	}
	_ = unix.Dup2(2, 1)
	f := os.NewFile(uintptr(fd), "onnx-ipc-out")
	return f, func() { _ = f.Close() }
}
