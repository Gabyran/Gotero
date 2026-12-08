package app

import (
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/attachname"
	"gotero/internal/pdf2zh"
	"gotero/internal/platform"
)

func TestWP3PDF2ZHPlainLanguageCopy(t *testing.T) {
	a := newV1App(t)
	mgr := pdf2zh.NewEnvManager(t.TempDir())
	a.pdf2zhSet.envMgrFn = func() *pdf2zh.EnvManager { return mgr }

	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(8)).Children(func() {
					a.pdf2zhModelPromptCard()
					a.settingsPDF2ZHLayoutCard()
					a.settingsPDF2ZHExportCard()
				})
			})
		})
	}, 820, 1400)
	tt.Frame()

	for _, want := range []string{
		"建议下载高精度公式与版面识别包（71.8 MB）",
		"一键下载离线版面组件，更准确保留双栏、图表与数学公式；不下载也可直接使用内置快速排版。",
		"高精度版面与公式识别",
		"未下载（约 71.8 MB）· 一键下载后可更准确识别公式、图表与多栏，不下载也能用内置快速排版",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing plain-language PDF2ZH text %q in %v", want, tt.Texts())
		}
	}
	for _, jargon := range []string{"DocLayout-YOLO", "ONNX", "SHA-256", "免 Python", "免 uv"} {
		for _, txt := range tt.Texts() {
			if strings.Contains(txt, jargon) {
				t.Fatalf("PDF2ZH settings still contains jargon %q in %q", jargon, txt)
			}
		}
	}

	// Downloading progress uses plain-language stage names without SHA-256 / ONNX Runtime.
	a.pdf2zhSet.downloading = true
	a.pdf2zhSet.dlStage = "model"
	a.pdf2zhSet.dlDoneBytes = 10 * 1024 * 1024
	a.pdf2zhSet.dlTotalBytes = 70 * 1024 * 1024
	bumpRev(a.pdf2zhSet.rev)
	tt.Frame()
	if !tt.HasText("正在下载版面识别模型：10 MB / 70 MB") {
		t.Fatalf("missing model download progress copy in %v", tt.Texts())
	}

	a.pdf2zhSet.dlStage = "runtime"
	bumpRev(a.pdf2zhSet.rev)
	tt.Frame()
	if !tt.HasText("正在下载离线运行组件：10 MB / 70 MB") {
		t.Fatalf("missing runtime download progress copy in %v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "ONNX") || strings.Contains(txt, "SHA-256") {
			t.Fatalf("downloading progress contains jargon in %q", txt)
		}
	}

	// Ready state.
	a.pdf2zhSet.downloading = false
	a.pdf2zhSet.status.LayoutModelReady = true
	a.pdf2zhSet.status.RuntimeReady = true
	a.pdf2zhSet.status.ONNXActive = true
	bumpRev(a.pdf2zhSet.rev)
	tt.Frame()
	if !tt.HasText("已就绪，导出双语 PDF 与沉浸双语阅读时将自动识别公式、表格与多栏") {
		t.Fatalf("missing ready copy in %v", tt.Texts())
	}

	// Engine selector when external BabelDOC is detected.
	a.pdf2zhSet.status.BabelDOCReady = true
	a.pdf2zhSet.status.BabelDOCPath = "/usr/local/bin/babeldoc"
	tt2 := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(8)).Children(a.settingsPDF2ZHExportCard)
		})
	}, 820, 900)
	tt2.Frame()
	if !tt2.HasText("内置引擎（推荐，自动结合高精度版面识别）") {
		t.Fatalf("missing plain engine option in %v", tt2.Texts())
	}
	for _, txt := range tt2.Texts() {
		if strings.Contains(txt, "DocLayout-YOLO") || strings.Contains(txt, "ONNX") {
			t.Fatalf("engine selector contains jargon in %q", txt)
		}
	}
}

func TestWP3OpenURLHintAndPlaceholder(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneAdvanced
	tt := newV1Tester(t, a.settingsView, 760, 720)
	tt.Frame()

	if !tt.HasText("填入高校或机构图书馆的文献查询地址，即可在工具栏一键查找全文") {
		t.Fatalf("missing default OpenURL hint in %v", tt.Texts())
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, "基准网址")
	if !ok {
		t.Fatalf("missing OpenURL text field")
	}
	if field.Placeholder != "例如 https://library.example.edu/openurl" {
		t.Fatalf("OpenURL placeholder = %q, want %q", field.Placeholder, "例如 https://library.example.edu/openurl")
	}

	if err := a.st.SetPref(prefOpenURLName, "北京大学图书馆"); err != nil {
		t.Fatal(err)
	}
	tt2 := newV1Tester(t, a.settingsView, 760, 720)
	tt2.Frame()
	if !tt2.HasText("北京大学图书馆 · 用于在工具栏一键查找机构全文") {
		t.Fatalf("missing named OpenURL hint in %v", tt2.Texts())
	}
}

func TestWP3GeneralPaneHintsAndRenameReset(t *testing.T) {
	a, tt := settingsTester(t)

	for _, want := range []string{
		"填 0 表示永不自动清空回收站",
		"开启上方自动重命名后可用；也会同步重命名指向外部文件夹的链接附件",
		"可用变量：{{ firstCreator }} 作者、{{ year }} 年份、{{ title }} 标题",
	} {
		if !tt.HasText(want) {
			t.Fatalf("general pane missing %q in %v", want, tt.Texts())
		}
	}

	resetBtn, ok := tt.AccessByRole(ui.RoleButton, "恢复默认")
	if !ok {
		t.Fatalf("missing 恢复默认 button")
	}
	if !resetBtn.Disabled {
		t.Fatalf("expected 恢复默认 button disabled when template equals DefaultTemplate")
	}

	info, ok := tt.AccessByRole(ui.RoleTextField, "文件名格式")
	if !ok {
		t.Fatal("rename template input not found")
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("{{ title }}")
	tt.Frame()

	if got := a.st.Pref(prefRenameTemplate, ""); got != "{{ title }}" {
		t.Fatalf("template pref = %q, want {{ title }}", got)
	}
	resetBtn, ok = tt.AccessByRole(ui.RoleButton, "恢复默认")
	if !ok || resetBtn.Disabled {
		t.Fatalf("expected 恢复默认 button enabled after modifying template; info=%+v", resetBtn)
	}

	if err := tt.Click("恢复默认"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if got := a.st.Pref(prefRenameTemplate, ""); got != attachname.DefaultTemplate {
		t.Fatalf("template pref after reset = %q, want %q", got, attachname.DefaultTemplate)
	}
	if !tt.HasText("Elguera - 1967 - Voces del invierno") {
		t.Fatalf("preview not restored after reset: %v", tt.Texts())
	}
	resetBtn, ok = tt.AccessByRole(ui.RoleButton, "恢复默认")
	if !ok || !resetBtn.Disabled {
		t.Fatalf("expected 恢复默认 button disabled again after reset; info=%+v", resetBtn)
	}
}

func TestWP3CiteCopyWithFormattingDynamicDescAndReaderZoom(t *testing.T) {
	a := st2cApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	_ = a.st.SetPref("cite.style", st2cStyleID(t, a, "/apa"))
	_ = a.setQuickCopyFormat(quickCopyFormat{style: st2cStyleID(t, a, "/apa"), locale: "zh-CN"})
	a.loadStyles()

	a.set.pane = paneCite
	tt := newV1Tester(t, a.settingsView, 760, 900)
	tt.Frame()

	if !tt.HasText("粘进 Word 时保留斜体和上标") {
		t.Fatalf("cite pane missing plain copy description: %v", tt.Texts())
	}

	// Switch quick-copy to an exporter translator (e.g. BibTeX).
	formats := a.exportFormats()
	if len(formats) == 0 {
		t.Fatal("expected at least one export format")
	}
	_ = a.setQuickCopyFormat(quickCopyFormat{translator: formats[0].id, locale: "zh-CN"})
	tt2 := newV1Tester(t, a.settingsView, 760, 900)
	tt2.Frame()
	if !tt2.HasText("当前拖放格式为导出器（如 BibTeX），仅引用样式支持带格式复制") {
		t.Fatalf("cite pane missing exporter copy-with-formatting hint: %v", tt2.Texts())
	}

	// Reader zoom labels match Reader toolbar.
	a.set.pane = paneReader
	tt3 := newV1Tester(t, a.settingsView, 760, 900)
	tt3.Frame()
	for _, want := range []string{"适应宽度", "适应整页"} {
		if !tt3.HasText(want) {
			t.Fatalf("reader pane missing unified zoom label %q in %v", want, tt3.Texts())
		}
	}
	for _, old := range []string{"适合页宽", "适合页面"} {
		if tt3.HasText(old) {
			t.Fatalf("reader pane still has old zoom label %q in %v", old, tt3.Texts())
		}
	}
}

func TestWP3BrandCapitalization(t *testing.T) {
	a := prefsTestApp(t)

	// About window.
	ttAbout := newV1Tester(t, a.aboutView, 480, 450)
	ttAbout.Frame()
	if !ttAbout.HasText("Gotero") {
		t.Fatalf("aboutView missing Gotero title: %v", ttAbout.Texts())
	}
	if !ttAbout.HasText("Gotero 是自由软件，依照 GNU Affero 通用公共许可证第 3 版（AGPL-3.0）发布。") {
		t.Fatalf("aboutView license line not capitalized: %v", ttAbout.Texts())
	}

	// Menus (Darwin + Windows).
	a.menuOS = platform.Darwin
	barMac := a.menuBarItems()
	if barMac[0].Label != "Gotero" {
		t.Fatalf("macOS app menu label = %q, want Gotero", barMac[0].Label)
	}
	if menuByLabel(barMac[0].Submenu, "关于 Gotero") == nil {
		t.Fatalf("macOS app menu missing 关于 Gotero")
	}

	a.menuOS = platform.Windows
	barWin := a.menuBarItems()
	helpMenu := barWin[len(barWin)-1].Submenu
	if menuByLabel(helpMenu, "关于 Gotero") == nil {
		t.Fatalf("Windows help menu missing 关于 Gotero")
	}

	// General pane brand copy.
	a.set.pane = paneGeneral
	ttGen := newV1Tester(t, a.settingsView, 760, 900)
	ttGen.Frame()
	for _, want := range []string{
		"Gotero 可以根据上级条目的元数据（如标题、作者等）自动重命名文件，并在你进行更改时保持文件名同步。下载的文件始终会根据上级条目进行初始命名。",
		"附件标题与文件名不同。为了支持某些工作流，Gotero 可以在条目列表中显示文件名而不是附件标题。",
	} {
		if !ttGen.HasText(want) {
			t.Fatalf("general pane missing capitalized brand copy %q", want)
		}
	}

	// Reader pane file handler label ("Gotero 阅读器").
	a.set.pane = paneReader
	ttReader := newV1Tester(t, a.settingsView, 760, 1000)
	ttReader.Frame()
	if err := ttReader.Click("别的文件用什么打开"); err != nil {
		t.Fatal(err)
	}
	ttReader.Frame()
	if !ttReader.HasText("Gotero 阅读器") {
		t.Fatalf("reader pane missing Gotero 阅读器 in %v", ttReader.Texts())
	}

	// Export option, base path prompt, data dir restart text.
	if got := exportOptionLabels["includeAppLinks"]; got != "包括 Gotero 链接" {
		t.Fatalf("includeAppLinks label = %q, want 包括 Gotero 链接", got)
	}
	if basePathWithinDataDirPrompt != "不能将链接附件基础目录设在 Gotero 数据目录内。" {
		t.Fatalf("basePathWithinDataDirPrompt = %q", basePathWithinDataDirPrompt)
	}
	a.set.dataDirMigrate = false
	if got := a.dataDirRestartText(); got != "Gotero 必须重启才能使变更生效。" {
		t.Fatalf("dataDirRestartText() = %q", got)
	}
	a.set.dataDirMigrate = true
	a.setSig().dataDirPending.Set(filepath.Join(t.TempDir(), "NewGotero"))
	if got := a.dataDirRestartText(); !strings.HasPrefix(got, "Gotero 必须重启才能使变更生效。") {
		t.Fatalf("dataDirRestartText() migrate = %q", got)
	}
}
