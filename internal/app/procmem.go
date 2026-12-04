package app

import "runtime"

func heapMB() int {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return int(ms.HeapAlloc >> 20)
}

func readerMemLimit(budgetMB int) int64 {
	budget := int64(budgetMB) << 20
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return int64(ms.HeapAlloc+ms.StackInuse) + budget
}
