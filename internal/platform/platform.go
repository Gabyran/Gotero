package platform

import "runtime"

const (
	Darwin  = "darwin"
	Windows = "windows"
	Linux   = "linux"
)

func Current() string { return runtime.GOOS }

func Normalize(goos string) string {
	switch goos {
	case Darwin, Windows, Linux:
		return goos
	}
	return Linux
}
