//go:build windows

package pdf

import "runtime"

func maxRSS() float64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return float64(ms.Sys)
}
