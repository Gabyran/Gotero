package platform

import "strings"

type Mod uint8

const (
	ModCmd Mod = 1 << iota
	ModShift
	ModAlt
)

func FileManager(goos string) string {
	switch Normalize(goos) {
	case Darwin:
		return "访达"
	case Windows:
		return "资源管理器"
	}
	return "文件管理器"
}

func RevealLabel(goos string) string {
	switch Normalize(goos) {
	case Darwin:
		return "在访达中显示"
	case Windows:
		return "在资源管理器中显示"
	}
	return "在文件管理器中显示"
}

func modNames(goos string) []string {
	switch Normalize(goos) {
	case Darwin:
		return []string{"⌘", "⇧", "⌥"}
	case Windows:
		return []string{"Ctrl", "Shift", "Alt"}
	}
	return []string{"Ctrl", "Shift", "Alt"}
}

func Shortcut(goos string, mods Mod, key string) string {
	names := modNames(goos)
	var parts []string
	for i, m := range []Mod{ModCmd, ModShift, ModAlt} {
		if mods&m == 0 {
			continue
		}
		parts = append(parts, names[i])
	}
	if key != "" {
		parts = append(parts, key)
	}
	if Normalize(goos) == Darwin {
		return strings.Join(parts, "")
	}
	return strings.Join(parts, "+")
}
