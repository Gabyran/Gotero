//go:build !windows

package app

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

func nowRSSMB() int {
	if runtime.GOOS != "darwin" {
		return rssMB()
	}
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return rssMB()
	}
	v, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return rssMB()
	}
	return v / 1024
}

func rssMB() int {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return heapMB()
	}
	if runtime.GOOS == "darwin" {
		return int(ru.Maxrss / (1 << 20))
	}
	return int(ru.Maxrss / 1024)
}
