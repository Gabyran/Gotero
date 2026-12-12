package wordint

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func winInstallTestDirs(t *testing.T) []string {
	t.Helper()
	return []string{
		filepath.Join(t.TempDir(), "STARTUP"),
		filepath.Join(t.TempDir(), "Word", "STARTUP"),
	}
}

func TestWinInstallWritesTemplate(t *testing.T) {
	dirs := winInstallTestDirs(t)
	tmpl := []byte("fake template")
	if err := winInstallDirs(dirs, tmpl); err != nil {
		t.Fatal(err)
	}
	for _, dir := range dirs {
		got, err := os.ReadFile(winTemplatePath(dir))
		if err != nil {
			t.Fatalf("读 %s：%v", winTemplatePath(dir), err)
		}
		if !bytes.Equal(got, tmpl) {
			t.Fatalf("%s 内容和模板不一致", winTemplatePath(dir))
		}
	}
}

func TestWinInstallCheckStates(t *testing.T) {
	dirs := winInstallTestDirs(t)
	tmpl := []byte("fake template")

	st := winInstallCheck(true, dirs, tmpl, true)
	if st.Installed || st.Outdated || !st.WordFound {
		t.Fatalf("没装时装态不对：%+v", st)
	}

	if err := winInstallDirs(dirs, tmpl); err != nil {
		t.Fatal(err)
	}
	st = winInstallCheck(true, dirs, tmpl, true)
	if !st.Installed || st.Outdated {
		t.Fatalf("装好后的状态不对：%+v", st)
	}

	if err := os.WriteFile(winTemplatePath(dirs[1]), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	st = winInstallCheck(true, dirs, tmpl, true)
	if !st.Installed || !st.Outdated {
		t.Fatalf("有一个目录里的模板旧了应当算过时：%+v", st)
	}

	if err := winInstallDirs(dirs, tmpl); err != nil {
		t.Fatal(err)
	}
	st = winInstallCheck(true, dirs, tmpl, true)
	if !st.Installed || st.Outdated {
		t.Fatalf("重装后应当是最新的：%+v", st)
	}
}

func TestWinInstallCheckWithoutTemplateAsset(t *testing.T) {
	dirs := winInstallTestDirs(t)
	if err := winInstallDirs(dirs, []byte("fake")); err != nil {
		t.Fatal(err)
	}
	st := winInstallCheck(true, dirs, nil, false)
	if st.Installed || st.Outdated {
		t.Fatalf("没有打包模板时不该报告已安装：%+v", st)
	}
	if !st.WordFound {
		t.Fatal("应当保留 WordFound")
	}
}

func TestWinInstallNoDirs(t *testing.T) {
	if err := winInstallDirs(nil, []byte("x")); err == nil {
		t.Fatal("没有启动目录时应当报错")
	}
}

func TestWinInstallNoTemplate(t *testing.T) {
	dirs := winInstallTestDirs(t)
	err := winInstallDirs(dirs, nil)
	if err == nil {
		t.Fatal("没有模板时应当报错")
	}
	if err != errWinNoTemplate {
		t.Fatalf("错误是 %v，应为 errWinNoTemplate", err)
	}
	if strings.Contains(err.Error(), "放回仓库") || strings.Contains(err.Error(), "assets/wordwin") {
		t.Fatalf("安装报错不应包含开发备忘或仓库路径：%q", err.Error())
	}
	if _, statErr := os.Stat(winTemplatePath(dirs[0])); !os.IsNotExist(statErr) {
		t.Fatal("没模板时不该写出空文件")
	}
}

func TestWinUninstall(t *testing.T) {
	dirs := winInstallTestDirs(t)
	tmpl := []byte("fake template")
	if err := winInstallDirs(dirs, tmpl); err != nil {
		t.Fatal(err)
	}
	if err := winUninstallDirs(dirs); err != nil {
		t.Fatal(err)
	}
	for _, dir := range dirs {
		if _, err := os.Stat(winTemplatePath(dir)); !os.IsNotExist(err) {
			t.Fatalf("%s 应当被删掉：%v", winTemplatePath(dir), err)
		}
	}
	if err := winUninstallDirs(dirs); err != nil {
		t.Fatalf("重复卸载不该报错：%v", err)
	}
	if err := winUninstallDirs([]string{filepath.Join(t.TempDir(), "missing")}); err != nil {
		t.Fatalf("目录不存在时卸载不该报错：%v", err)
	}
}

func TestWinFoundWord(t *testing.T) {
	if !winFoundWord(nil, true) {
		t.Fatal("注册表里有 Office 就该认为装了 Word")
	}
	if winFoundWord(nil, false) {
		t.Fatal("既没注册表也没目录时不该认为装了 Word")
	}
	dir := t.TempDir()
	if !winFoundWord([]string{dir}, false) {
		t.Fatal("启动目录存在就该认为装了 Word")
	}
	if winFoundWord([]string{filepath.Join(dir, "missing")}, false) {
		t.Fatal("目录不存在时不该认为装了 Word")
	}
}

func TestWinTemplateAssets(t *testing.T) {
	src, ok := winVBASource()
	if !ok {
		t.Fatal("没有内嵌 VBA 源码")
	}
	for _, want := range []string{
		`Attribute VB_Name = "Gotero"`,
		`"addCitation"`,
		`"editCitation"`,
		`"addEditCitation"`,
		`"addBibliography"`,
		`"editBibliography"`,
		`"addEditBibliography"`,
		`"addNote"`,
		`"refresh"`,
		`"removeCodes"`,
		`"setDocPrefs"`,
		"/integration/macWordCommand",
		"WinHttp.WinHttpRequest.5.1",
		"request.Status",
		"AscW(",
		"control As IRibbonControl",
	} {
		if !bytes.Contains(src, []byte(want)) {
			t.Fatalf("VBA 源码里缺少 %q", want)
		}
	}
	if bytes.Contains(src, []byte("ADODB.Stream")) {
		t.Fatal("VBA 源码不应依赖带 UTF-8 BOM 的 ADODB.Stream")
	}
	for i, b := range src {
		if b > 0x7F {
			t.Fatalf("VBA 源码第 %d 字节是非 ASCII（0x%02X），在 Windows CP1252 下会乱码", i, b)
		}
	}
	ribbon, ok := winRibbonXML()
	if !ok {
		t.Fatal("没有内嵌 ribbon 配置")
	}
	for _, want := range []string{
		"http://schemas.microsoft.com/office/2006/01/customui",
		"Gotero.GoteroRibbonAddEditCitation",
		"Gotero.GoteroRibbonInsertCitation",
		"Gotero.GoteroRibbonEditCitation",
		"Gotero.GoteroRibbonAddNote",
		"Gotero.GoteroRibbonAddEditBibliography",
		"Gotero.GoteroRibbonRefresh",
		"Gotero.GoteroRibbonRemoveCodes",
		"Gotero.GoteroRibbonSetDocPrefs",
	} {
		if !bytes.Contains(ribbon, []byte(want)) {
			t.Fatalf("ribbon 配置里缺少 %q", want)
		}
	}
}

func TestWinInstallKeepsGoingWhenOneDirFails(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(blocker, "STARTUP")
	good := filepath.Join(t.TempDir(), "STARTUP")
	tmpl := []byte("fake template")
	if err := winInstallDirs([]string{bad, good}, tmpl); err != nil {
		t.Fatalf("有一个目录写不进去时不该整体失败：%v", err)
	}
	if _, err := os.Stat(winTemplatePath(good)); err != nil {
		t.Fatalf("能写的目录应当写进去了：%v", err)
	}
	if err := winInstallDirs([]string{bad}, tmpl); err == nil {
		t.Fatal("所有目录都写不进去时应当报错")
	}
}
