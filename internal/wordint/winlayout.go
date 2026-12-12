package wordint

import (
	"path/filepath"
	"strconv"
	"strings"
)

const (
	winOfficeKeyRoot    = `Software\Microsoft\Office`
	winWordOptionsLeaf  = `Word\Options`
	winStartupRegValue  = "STARTUP-PATH"
	winStartupLeaf      = "STARTUP"
	winTemplateFileName = "Gotero.dotm"
	winInstallAssetDir  = "assets/wordwin"
)

var winOfficeVersionHints = []string{"16.0", "15.0", "14.0", "12.0"}

func winWordOptionsKey(version string) string {
	return winOfficeKeyRoot + `\` + version + `\` + winWordOptionsLeaf
}

func winStartupValueName() string {
	return winStartupRegValue
}

func winStartupFallbackDir(appData string) string {
	if strings.TrimSpace(appData) == "" {
		return ""
	}
	return filepath.Join(appData, "Microsoft", "Word", winStartupLeaf)
}

func winTemplatePath(dir string) string {
	return filepath.Join(dir, winTemplateFileName)
}

func winLooksLikeOfficeVersion(name string) bool {
	parts := strings.Split(name, ".")
	if len(parts) != 2 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		if _, err := strconv.Atoi(p); err != nil {
			return false
		}
	}
	return true
}

func winStartupDirs(startupPaths []string, appData string) []string {
	out := make([]string, 0, len(startupPaths)+1)
	seen := map[string]bool{}
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		dir = filepath.Clean(dir)
		key := strings.ToLower(dir)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, dir)
	}
	for _, p := range startupPaths {
		add(p)
	}
	add(winStartupFallbackDir(appData))
	return out
}

func winRegStatusOK(rc uintptr) bool {
	return uint32(rc) == 0
}

func winAppDataFallback(appData, userProfile string) string {
	if dir := strings.TrimSpace(appData); dir != "" {
		return dir
	}
	if up := strings.TrimSpace(userProfile); up != "" {
		return filepath.Join(up, "AppData", "Roaming")
	}
	return ""
}
