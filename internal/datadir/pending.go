package datadir

import (
	"fmt"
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
	if SamePath(target, src) {
		return ClearPending(configDir)
	}
	if err := Migrate(src, target); err != nil {
		s := Load(configDir)
		s.Pending = ""
		s.LastError = fmt.Sprintf("迁移数据目录到 %s 失败：%v", target, err)
		_ = Save(configDir, s)
		return err
	}
	return SetDataDir(configDir, target)
}

func MarkPending(configDir, dir string) error {
	return SetPending(configDir, dir)
}

func CancelPending(configDir string) error {
	return ClearPending(configDir)
}
