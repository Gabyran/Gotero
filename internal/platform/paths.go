package platform

import (
	"path/filepath"
	"strings"
)

func ConfigDir(goos, home, appData string) string {
	if Normalize(goos) == Windows {
		if appData != "" {
			return filepath.Join(appData, "Gotero")
		}
		if home != "" {
			return filepath.Join(home, "AppData", "Roaming", "Gotero")
		}
		return "Gotero"
	}
	if home == "" {
		return ".config/gotero"
	}
	return filepath.Join(home, ".config", "gotero")
}

func DataDir(goos, home, localAppData string) string {
	if Normalize(goos) == Windows {
		if localAppData != "" {
			return filepath.Join(localAppData, "Gotero")
		}
		if home != "" {
			return filepath.Join(home, "AppData", "Local", "Gotero")
		}
		return "Gotero"
	}
	if home == "" {
		return "Gotero"
	}
	return filepath.Join(home, "Gotero")
}

func Within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
