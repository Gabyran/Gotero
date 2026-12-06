//go:build !windows

package importer

import (
	"errors"
	"os"
	"syscall"
)

func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC)
}

func isRetryableFileLock(err error) bool {
	if err == nil || os.IsNotExist(err) || isDiskFull(err) {
		return false
	}
	return errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EAGAIN)
}
