//go:build mygo_v0_pending

package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
)

func TestWP12GeneralPaneCardsAndSwitch(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneGeneral
	tt := ui.NewTester(a.settingsView, 760, 900)
	tt.Frame()

	for _, want := range []string{
		"常规",
		"语言、文件抓取与附件自动重命名规则。",
		"语言",
		"文件处理",
		"文件重命名",
		"附件标题",
		"杂项",
		"基于关键词和主题词自动为条目添加标签",
		"自动删除回收站内时间超过",
	} {
		if !tt.HasText(want) {
			t.Fatalf("general pane missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("图书馆定位") || tt.HasText("PDF 打开方式") || tt.HasText("文字选择批注模式") {
		t.Fatalf("general pane still has migrated reader/openurl items: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "基于关键词和主题词自动为条目添加标签"); !ok {
		t.Fatal("expected RoleSwitch for automaticTags")
	}
	before := a.automaticTags()
	if err := tt.Click("基于关键词和主题词自动为条目添加标签"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.automaticTags() == before {
		t.Fatalf("automaticTags did not toggle from %v", before)
	}
}

func TestWP12ExportPaneCardsAndSwitch(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneExport
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{
		"导出",
		"文库一有变化就重写这些 .bib 文件，LaTeX 里直接引用。",
		"自动导出 .bib",
		"添加自动导出…",
	} {
		if !tt.HasText(want) {
			t.Fatalf("export pane missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("带格式复制") {
		t.Fatalf("export pane still has the quick copy switch: %v", tt.Texts())
	}
}

func TestWP12CitePaneCardsAndBadge(t *testing.T) {
	a := prefsTestApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()
	a.set.pane = paneCite
	tt := ui.NewTester(a.settingsView, 760, 1200)
	tt.Frame()

	for _, want := range []string{
		"引用",
		"复制引文、拖进 Word 时用哪种引用样式。",
		"右键「复制引文」",
		trf("拖进 Word、按 %s", cmdShiftHint("C")),
		"语言",
		"带格式复制",
		"已装的样式",
		"在线找样式…",
		"从文件添加…",
		"右键一个样式可以删掉",
	} {
		if !tt.HasText(want) {
			t.Fatalf("cite pane missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("删除选中的样式") {
		t.Fatalf("cite pane still has the delete button: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "带格式复制"); !ok {
		t.Fatal("expected RoleSwitch for 带格式复制")
	}
	if err := tt.Click("带格式复制"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.quickCopyFormat(t.Context()).html {
		t.Fatal("quickCopy HTML switch did not persist true")
	}
}

func TestWP12AdvancedPaneCardsOpenURLAndSwitch(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneAdvanced
	tt := ui.NewTester(a.settingsView, 760, 720)
	tt.Frame()

	for _, want := range []string{
		"高级",
		"数据目录、AI 工具、联网查询与维护。",
		"文件放在哪",
		"数据目录",
		"链接附件的根目录",
		"AI 工具",
		"相关插件",
		"AI 工具连接",
		"联网查询",
		"Google Books 密钥",
		"图书馆定位（OpenURL）",
		"维护",
		"全文索引",
		"数据库检查与识别规则",
	} {
		if !tt.HasText(want) {
			t.Fatalf("advanced pane missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("基准网址"); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://openurl.example.edu")
	tt.Frame()
	if got := a.st.Pref(prefOpenURLResolver, ""); got != "https://openurl.example.edu" {
		t.Fatalf("openURL pref = %q", got)
	}

	if err := tt.Click("AI 工具连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.set.pane != panePlugins || a.set.plug != builtinPluginKey("mcp") {
		t.Fatalf("related row opened pane=%v plug=%q", a.set.pane, a.set.plug)
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "启用 AI 工具连接"); !ok {
		t.Fatalf("expected RoleSwitch for 启用 AI 工具连接")
	}
	if err := tt.Click("启用 AI 工具连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.st.PrefBool(prefMCPEnabled, false) {
		t.Fatal("MCP switch did not toggle prefMCPEnabled to true")
	}
}

func TestWP12Screenshots(t *testing.T) {
	if os.Getenv("GOTERO_WP12_SHOTS") == "" {
		t.Skip("set GOTERO_WP12_SHOTS=1 to write WP-12 verification screenshots")
	}
	outDir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	a := prefsTestApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	_ = a.st.SetPref("cite.style", bundledStyleID(t, a, "/apa"))
	a.loadStyles()

	autobibState.mu.Lock()
	oldTargets := append([]autobib.Target(nil), autobibState.targets...)
	oldStates := autobibState.states
	oldLoaded := autobibState.loaded
	autobibState.loaded = true
	autobibState.targets = []autobib.Target{
		{ID: "wp12-thesis", Path: "/Users/gotero/Documents/thesis.bib", Format: autobib.FormatBibLaTeX, ScopeName: "博士论文"},
		{ID: "wp12-lib", Path: "/Users/gotero/Documents/library.bib", Format: autobib.FormatBibTeX, ScopeName: "我的文库"},
	}
	autobibState.states = map[string]autobibTargetState{
		"wp12-thesis": {done: true, count: 186, at: time.Date(2026, 12, 4, 13, 20, 0, 0, time.Local)},
		"wp12-lib":    {done: true, count: 642, at: time.Date(2026, 12, 4, 13, 20, 0, 0, time.Local)},
	}
	autobibState.mu.Unlock()
	t.Cleanup(func() {
		autobibState.mu.Lock()
		autobibState.targets = oldTargets
		autobibState.states = oldStates
		autobibState.loaded = oldLoaded
		autobibState.mu.Unlock()
	})

	panes := []struct {
		name string
		pane int
	}{
		{"wp12-general", paneGeneral},
		{"wp12-reader", paneReader},
		{"wp12-export", paneExport},
		{"wp12-cite", paneCite},
		{"wp12-advanced", paneAdvanced},
	}

	tt := uxNewTester(a.settingsView, 760, 560)
	for _, p := range panes {
		a.set.pane = p.pane
		tt.SetDark(false)
		settle(tt, 2)
		uxWriteShot(t, tt, outDir, p.name+"-light.png")

		tt.SetDark(true)
		settle(tt, 2)
		uxWriteShot(t, tt, outDir, p.name+"-dark.png")
	}
}
