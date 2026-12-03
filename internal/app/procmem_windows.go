//go:build windows

package app

import (
	"syscall"
	"unsafe"
)

type processMemoryCounters struct {
	Size                       uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	getCurrentProcess    = kernel32.NewProc("GetCurrentProcess")
	psapi                = syscall.NewLazyDLL("psapi.dll")
	getProcessMemoryInfo = psapi.NewProc("GetProcessMemoryInfo")
)

func nowRSSMB() int { return rssMB() }

func rssMB() int {
	var pmc processMemoryCounters
	pmc.Size = uint32(unsafe.Sizeof(pmc))
	proc, _, _ := getCurrentProcess.Call()
	if proc == 0 {
		return heapMB()
	}
	ok, _, _ := getProcessMemoryInfo.Call(proc, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.Size))
	if ok == 0 {
		return heapMB()
	}
	return int(pmc.WorkingSetSize >> 20)
}
