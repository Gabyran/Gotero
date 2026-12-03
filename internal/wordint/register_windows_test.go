//go:build windows

package wordint

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWinRegistryReadsWithoutOffice(t *testing.T) {
	versions := winOfficeVersions()
	for _, v := range versions {
		if !winLooksLikeOfficeVersion(v) {
			t.Fatalf("注册表里读出了不像版本号的子键：%q", v)
		}
	}
	paths := winRegistryStartupPaths()
	for _, p := range paths {
		if p == "" {
			t.Fatal("启动目录不该是空字符串")
		}
		if p != filepath.Clean(p) {
			t.Fatalf("启动目录没有清理过：%q", p)
		}
	}
	_ = winMacrosBlocked()
	_ = winOfficeRegistered()
	_ = winTemplateInstalled()
}

func TestWinStartupDirListOnWindows(t *testing.T) {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		t.Skip("没有 APPDATA")
	}
	dirs := winStartupDirList()
	if len(dirs) == 0 {
		t.Fatal("至少有 %APPDATA% 兜底目录")
	}
	want := filepath.Join(appData, "Microsoft", "Word", "STARTUP")
	found := false
	for _, dir := range dirs {
		if filepath.Clean(dir) == filepath.Clean(want) {
			found = true
		}
	}
	if !found {
		t.Fatalf("启动目录里没有 %s：%v", want, dirs)
	}
}

func TestWinEnvExpandFromRegistry(t *testing.T) {
	got := regEnvExpand(`%APPDATA%\Microsoft\Word\STARTUP`)
	if got == `%APPDATA%\Microsoft\Word\STARTUP` {
		t.Skip("APPDATA 没有展开，可能是环境变量缺失")
	}
	if got == "" {
		t.Fatal("展开后是空的")
	}
	if got != regEnvExpand(got) {
		t.Fatalf("重复展开会变：%q", got)
	}
	if unexpanded := regEnvExpand("plain"); unexpanded != "plain" {
		t.Fatalf("没有百分号时应当原样返回：%q", unexpanded)
	}
}
