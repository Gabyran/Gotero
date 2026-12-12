package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/wordint"
)

func TestWordInstallStatusForOS(t *testing.T) {
	installed := wordint.InstallState{WordFound: true, Installed: true}
	winText := wordInstallStatusForOS("windows", installed)
	if !strings.Contains(winText, "Gotero 选项卡") || strings.Contains(winText, "Zotero 选项卡") {
		t.Fatalf("Windows 已安装文案应提示 Gotero 选项卡，实际：%q", winText)
	}
	macText := wordInstallStatusForOS("darwin", installed)
	if !strings.Contains(macText, "Zotero 选项卡") {
		t.Fatalf("macOS 已安装文案应保留 Zotero 选项卡，实际：%q", macText)
	}

	raw, err := os.ReadFile(filepath.Join("..", "i18n", "locales", "en-US.json"))
	if err != nil {
		t.Fatalf("读取 en-US.json 失败：%v", err)
	}
	var en map[string]string
	if err := json.Unmarshal(raw, &en); err != nil {
		t.Fatalf("解析 en-US.json 失败：%v", err)
	}
	if en[winText] == "" {
		t.Fatalf("en-US.json 缺少 Windows Word 文案翻译：%q", winText)
	}
}
