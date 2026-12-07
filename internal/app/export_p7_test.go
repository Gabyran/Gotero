package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func saveTestShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestExportDialogP7StatesAndScreenshots(t *testing.T) {
	a, _ := freshApp(t)
	a.st.SetPref("export.translator", "9cb70025-a888-4a29-a210-93ec52da40d4") // BibTeX
	a.exportScope([]int64{1, 2, 3}, "精读与综述", 10, true)

	// 1. Light mode BibTeX
	tt := newV1Tester(t, a.exportView, 480, 600)
	tt.SetScale(2)
	tt.Frame()
	for _, want := range []string{
		"导出 3 个条目",
		"来自「精读与综述」。",
		"格式",
		"BibTeX",
		"LaTeX、Overleaf 用",
		"RIS",
		"CSL JSON",
		"Zotero RDF",
		"其他格式",
		"CSV、MODS...",
		"BibTeX 选项",
		"带上笔记",
		"带上附件文件",
		"期刊名用缩写",
		"更多选项",
		"上次用的也是 BibTeX",
		"取消",
		"导出...",
	} {
		if !tt.HasText(want) {
			t.Fatalf("export light view missing %q; texts=%v", want, tt.Texts())
		}
	}
	// Verify styledTheme paper background (#fbfbf9) rather than default white/blue.
	img := tt.Image()
	bg := img.RGBAAt(10, 10)
	if bg.R != 0xfb || bg.G != 0xfb || bg.B != 0xf9 {
		t.Fatalf("expected Marginalia paper background #fbfbf9, got #%02x%02x%02x", bg.R, bg.G, bg.B)
	}
	saveTestShot(t, tt, "p7-wp4-export-light.png")

	// 2. Toggle more options disclosure
	if err := tt.Click("更多选项"); err != nil {
		t.Fatalf("click more options: %v", err)
	}
	if !tt.HasText("Unicode (UTF-8)") {
		t.Fatalf("expected charset selector after expanding more options; texts=%v", tt.Texts())
	}

	// 3. Switch to Zotero RDF and turn on attached files
	if err := tt.Click("Zotero RDF"); err != nil {
		t.Fatalf("click Zotero RDF: %v", err)
	}
	if !tt.HasText("Zotero RDF 选项") || !tt.HasText("带上所在分类") {
		t.Fatalf("Zotero RDF options missing; texts=%v", tt.Texts())
	}
	if err := tt.Click("带上附件文件"); err != nil {
		t.Fatalf("toggle attached files: %v", err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("附件里的批注也写进 PDF") {
		t.Fatalf("expected nested PDF annotation switch when file export enabled; texts=%v", tt.Texts())
	}
	saveTestShot(t, tt, "p7-wp4-export-files.png")

	// 4. Dark mode BibTeX
	if err := tt.Click("BibTeX"); err != nil {
		t.Fatal(err)
	}
	a.imp.exp.moreOpen = false
	a.imp.exp.sig().moreOpen.Set(false)
	tt.SetDark(true)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	saveTestShot(t, tt, "p7-wp4-export-dark.png")

	// 5. Error banner state
	tt.SetDark(false)
	a.imp.exp.errTitle = "没写进去"
	a.imp.exp.errMsg = "「下载」文件夹没有写入权限（permission denied）。换个文件夹再点一次导出。"
	a.imp.exp.lastPath = "/Users/demo/Downloads/精读与综述.bib"
	a.imp.exp.syncErrAndBusy()
	tt.Frame()
	for _, want := range []string{"没写进去", "文件名：精读与综述.bib"} {
		if !tt.HasText(want) {
			t.Fatalf("export error view missing %q; texts=%v", want, tt.Texts())
		}
	}
	saveTestShot(t, tt, "p7-wp4-export-err.png")

	// 6. Empty state (no selected items)
	a.exportScope(nil, "导出的条目", 0, false)
	et := newV1Tester(t, a.exportView, 480, 600)
	et.SetScale(2)
	et.Frame()
	for _, want := range []string{"导出", "导出选中的条目。", "现在没有选中条目", "取消", "导出..."} {
		if !et.HasText(want) {
			t.Fatalf("export empty view missing %q; texts=%v", want, et.Texts())
		}
	}
	if info, ok := et.AccessByRole(ui.RoleButton, "导出..."); !ok || !info.Disabled {
		t.Fatalf("expected disabled export button in empty state, got %+v ok=%v", info, ok)
	}
	saveTestShot(t, et, "p7-wp4-export-empty.png")
}
