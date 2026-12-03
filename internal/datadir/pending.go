package datadir

import (
	"path/filepath"
	"strings"
)

func Pending(configDir string) string {
	return strings.TrimSpace(Load(configDir).Pending)
}

func ApplyPending() error {
	if FromEnvironment() {
		return nil
	}
	configDir := ConfigDir()
	target := Pending(configDir)
	if target == "" {
		return nil
	}
	target = filepath.Clean(target)
	src := ResolveSaved(configDir)
	if target == src {
		return ClearPending(configDir)
	}
	if err := Migrate(src, target); err != nil {
		return err
	}
	return SetDataDir(configDir, target)
}

func MarkPending(configDir, dir string) error {
	return SetPending(configDir, dir)
}
