package app

import (
	"runtime"

	"gotero/internal/platform"
)

func revealLabel() string { return platform.RevealLabel(runtime.GOOS) }

func cmdHint(key string) string {
	return platform.Shortcut(runtime.GOOS, platform.ModCmd, key)
}

func cmdShiftHint(key string) string {
	return platform.Shortcut(runtime.GOOS, platform.ModCmd|platform.ModShift, key)
}

func cmdAltHint(key string) string {
	return platform.Shortcut(runtime.GOOS, platform.ModCmd|platform.ModAlt, key)
}

func modPrefix(mods platform.Mod) string {
	return platform.Shortcut(runtime.GOOS, mods, "")
}
