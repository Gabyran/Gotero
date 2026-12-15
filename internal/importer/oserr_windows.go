//go:build windows

package importer

import (
	"errors"
	"os"
	"syscall"
)

const (
	winErrAccessDenied     syscall.Errno = 5
	winErrSharingViolation syscall.Errno = 32
	winErrLockViolation    syscall.Errno = 33
	winErrHandleDiskFull   syscall.Errno = 39
	winErrDiskFull         syscall.Errno = 112
)

func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) ||
		errors.Is(err, winErrDiskFull) ||
		errors.Is(err, winErrHandleDiskFull)
}

func isRetryableFileLock(err error) bool {
	if err == nil || os.IsNotExist(err) || isDiskFull(err) {
		return false
	}
	return os.IsPermission(err) ||
		errors.Is(err, syscall.EBUSY) ||
		errors.Is(err, syscall.EAGAIN) ||
		errors.Is(err, winErrAccessDenied) ||
		errors.Is(err, winErrSharingViolation) ||
		errors.Is(err, winErrLockViolation)
}
