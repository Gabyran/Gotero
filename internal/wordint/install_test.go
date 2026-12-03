package wordint

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func installTestHome(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("Word 插件只在 macOS 上安装")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

func installTestTargets(t *testing.T, home string) (string, string) {
	t.Helper()
	dotm, err := installDotmPath()
	if err != nil {
		t.Fatal(err)
	}
	scpt, err := installScptPath()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dotm, scpt} {
		if !strings.HasPrefix(p, home+string(os.PathSeparator)) {
			t.Fatalf("路径 %s 不在临时 HOME 里", p)
		}
	}
	return dotm, scpt
}

func installTestCheckFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s：%v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s 内容和内嵌版本不一致", path)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o644 {
		t.Fatalf("%s 权限是 %v，应为 0644", path, perm)
	}
}

func TestInstallWritesFiles(t *testing.T) {
	home := installTestHome(t)
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	dotm, scpt := installTestTargets(t, home)
	installTestCheckFile(t, dotm, dotmAsset)
	installTestCheckFile(t, scpt, scptAsset)

	st := CheckInstall()
	if !st.Installed {
		t.Fatalf("刚装好应当已安装：%+v", st)
	}
	if st.Outdated {
		t.Fatalf("刚装好不该显示有更新：%+v", st)
	}
}

func TestInstallOutdatedAfterChange(t *testing.T) {
	home := installTestHome(t)
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	dotm, _ := installTestTargets(t, home)
	if err := os.WriteFile(dotm, []byte("old template"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := CheckInstall()
	if !st.Installed || !st.Outdated {
		t.Fatalf("改了模板后应当既已安装又过时：%+v", st)
	}
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	st = CheckInstall()
	if !st.Installed || st.Outdated {
		t.Fatalf("重装后应当是最新的：%+v", st)
	}
	installTestCheckFile(t, dotm, dotmAsset)
}

func TestInstallOutdatedAfterScriptChange(t *testing.T) {
	home := installTestHome(t)
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	_, scpt := installTestTargets(t, home)
	if err := os.WriteFile(scpt, []byte("old script"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := CheckInstall()
	if !st.Installed || !st.Outdated {
		t.Fatalf("改了脚本后应当既已安装又过时：%+v", st)
	}
}

func TestInstallMissingFilesNotInstalled(t *testing.T) {
	home := installTestHome(t)
	dotm, scpt := installTestTargets(t, home)
	if _, err := os.Stat(dotm); !os.IsNotExist(err) {
		t.Fatalf("测试环境里不该已有模板：%v", err)
	}
	if _, err := os.Stat(scpt); !os.IsNotExist(err) {
		t.Fatalf("测试环境里不该已有脚本：%v", err)
	}
	st := CheckInstall()
	if st.Installed || st.Outdated {
		t.Fatalf("没装过不该显示已安装：%+v", st)
	}
}

func TestInstallExtractDylib(t *testing.T) {
	installTestHome(t)
	dir := t.TempDir()
	path, err := ExtractDylib(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "word", installDylibName)
	if path != want {
		t.Fatalf("路径是 %s，应为 %s", path, want)
	}
	if _, err := os.Stat(path + installSumSuffix); err != nil {
		t.Fatalf("没有写下版本记录：%v", err)
	}
	out, err := exec.Command("/usr/bin/codesign", "-v", path).CombinedOutput()
	if err != nil {
		t.Fatalf("签名校验失败：%v %s", err, strings.TrimSpace(string(out)))
	}
}

func TestInstallExtractDylibIdempotent(t *testing.T) {
	installTestHome(t)
	dir := t.TempDir()
	path, err := ExtractDylib(dir)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	again, err := ExtractDylib(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again != path {
		t.Fatalf("第二次返回 %s，应为 %s", again, path)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(old) {
		t.Fatalf("第二次不该重写文件，mtime 变成了 %v", fi.ModTime())
	}
	signed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(signed, dylibAsset) {
		t.Fatal("落盘文件应当是签名后的版本")
	}
	out, err := exec.Command("/usr/bin/codesign", "-v", path).CombinedOutput()
	if err != nil {
		t.Fatalf("签名校验失败：%v %s", err, strings.TrimSpace(string(out)))
	}
}
