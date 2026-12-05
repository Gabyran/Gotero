package app

import (
	"os"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestSettingsKitSwitchRowToggles(t *testing.T) {
	a := &App{}
	on := false
	changes := 0
	tt := ui.NewTester(func(c *ui.Context) {
		a.settingsHead(c, "常规", "文件、附件和杂项")
		a.settingsCap(c, "文件处理", nil)
		a.settingsCard(c, func() {
			if a.settingsSwitchRow(c, "kit-a", "自动检索元数据", "导入 PDF 时去查", &on) {
				changes++
			}
			a.settingsRowSep(c)
			a.settingsRow(c, "说明行", "", nil)
		})
	}, 760, 560)
	tt.Frame()
	for _, want := range []string{"常规", "文件处理", "自动检索元数据", "导入 PDF 时去查", "说明行"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("自动检索元数据"); err != nil {
		t.Fatalf("click label: %v", err)
	}
	tt.Frame()
	if !on || changes != 1 {
		t.Fatalf("after label click on=%v changes=%d", on, changes)
	}
}

func TestSettingsSidebarGroupsAndOrder(t *testing.T) {
	_, tt := settingsTester(t)

	wantOrder := []string{
		"常规", "外观", "快捷键", "菜单管理", "高级",
		"同步", "浏览器扩展", "标签", "引用", "导出",
		"阅读器", "插件",
	}
	for _, p := range builtinPlugins() {
		wantOrder = append(wantOrder, tr(p.Name))
	}
	var gotOrder []string
	yByName := map[string]float32{}
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleTreeItem && info.Bounds.X < 180 {
			gotOrder = append(gotOrder, info.Name)
			yByName[info.Name] = info.Bounds.Y
		}
	}
	if len(gotOrder) != len(wantOrder) {
		t.Fatalf("sidebar item count = %d (%v), want %d (%v)", len(gotOrder), gotOrder, len(wantOrder), wantOrder)
	}
	for i := range wantOrder {
		if gotOrder[i] != wantOrder[i] {
			t.Fatalf("sidebar item[%d] = %q, want %q (all=%v)", i, gotOrder[i], wantOrder[i], gotOrder)
		}
	}

	libCap, ok := tt.Find("文库")
	if !ok || libCap.X >= 180 {
		t.Fatalf("missing sidebar group header 文库: %v %+v", ok, libCap)
	}
	readCap, ok := tt.Find("阅读")
	if !ok || readCap.X >= 180 {
		t.Fatalf("missing sidebar group header 阅读: %v %+v", ok, readCap)
	}
	if !(yByName["高级"] < libCap.Y && libCap.Y < yByName["同步"]) {
		t.Fatalf("文库 header not between 高级 (%.1f) and 同步 (%.1f): %.1f", yByName["高级"], yByName["同步"], libCap.Y)
	}
	if !(yByName["导出"] < readCap.Y && readCap.Y < yByName["阅读器"]) {
		t.Fatalf("阅读 header not between 导出 (%.1f) and 阅读器 (%.1f): %.1f", yByName["导出"], yByName["阅读器"], readCap.Y)
	}

	seenIcons := map[string]string{}
	for i, ic := range paneIcons {
		if prev, dup := seenIcons[ic]; dup {
			t.Fatalf("duplicate sidebar icon %q for %q and %q", ic, prev, paneKeys[i])
		}
		seenIcons[ic] = paneKeys[i]
	}
	for key, wantIcon := range map[string]string{
		"capture":   "puzzle",
		"translate": "languages",
		"terms":     "book",
		"keys":      "keyboard",
	} {
		idx := -1
		for i, k := range paneKeys {
			if k == key {
				idx = i
				break
			}
		}
		if idx < 0 || paneIcons[idx] != wantIcon {
			t.Fatalf("pane %q icon = %q, want %q", key, paneIcons[idx], wantIcon)
		}
	}
}

func TestSettingsSidebarArrowNavigation(t *testing.T) {
	a, tt := settingsTester(t)

	if err := tt.Click("常规"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settingsPaneIndex() != paneGeneral {
		t.Fatalf("initial pane = %d, want %d", a.settingsPaneIndex(), paneGeneral)
	}

	type step struct {
		pane int
		plug string
	}
	wantStep := []step{
		{paneAppearance, ""}, {paneShortcuts, ""}, {paneMenus, ""}, {paneAdvanced, ""},
		{paneSync, ""}, {paneCapture, ""}, {paneTags, ""}, {paneCite, ""}, {paneExport, ""},
		{paneReader, ""}, {panePlugins, ""},
	}
	for _, p := range builtinPlugins() {
		wantStep = append(wantStep, step{panePlugins, builtinPluginKey(p.ID)})
	}
	for _, want := range wantStep {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if got := a.settingsPaneIndex(); got != want.pane || a.set.plug != want.plug {
			t.Fatalf("after KeyDown: pane = %d (%s) plug=%q, want %d (%s) plug=%q", got, paneKeys[got], a.set.plug, want.pane, paneKeys[want.pane], want.plug)
		}
	}

	last := wantStep[len(wantStep)-1]
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.set.plug != last.plug {
		t.Fatalf("after extra KeyDown at end: plug = %q, want %q", a.set.plug, last.plug)
	}

	prev := wantStep[len(wantStep)-2]
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.set.plug != prev.plug {
		t.Fatalf("after KeyUp: plug = %q, want %q", a.set.plug, prev.plug)
	}
}

func TestSettingsGeneralUsesSwitchesNotCheckboxes(t *testing.T) {
	a := prefsTestApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()
	tt := ui.NewTester(a.settingsView, 760, 960)
	tt.Frame()

	if tt.HasText("配色方案") {
		t.Fatalf("color scheme should no longer be on general pane: %v", tt.Texts())
	}
	for _, want := range []string{"语言", "界面语言", "配色和字号在「外观」里", "文件处理", "文件重命名", "附件标题"} {
		if !tt.HasText(want) {
			t.Fatalf("missing general text %q: %v", want, tt.Texts())
		}
	}

	switchLabels := []string{
		"保存条目时自动附加相关的 PDF 文档及其他文件",
		"自动检索 PDF 和电子书的元数据",
		"从网页创建条目时自动抓取网页快照",
		"根据上级条目元数据自动重命名附件文件",
		"重命名链接附件",
		"在条目列表中显示附件文件名",
	}
	for _, label := range switchLabels {
		if _, ok := tt.AccessByRole(ui.RoleSwitch, label); !ok {
			t.Fatalf("expected RoleSwitch for %q", label)
		}
		if _, ok := tt.AccessByRole(ui.RoleCheckBox, label); ok {
			t.Fatalf("unexpected RoleCheckBox for %q", label)
		}
	}

	if err := tt.Click("自动检索 PDF 和电子书的元数据"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.autoRecognize() {
		t.Fatal("switch click did not toggle autoRecognizeFiles off")
	}
}

func TestSettingsColorSchemeMovedToAppearance(t *testing.T) {
	a, tt := settingsTester(t)
	var applied []mygo.ThemeSource
	a.set.applyTheme = func(src mygo.ThemeSource) {
		applied = append(applied, src)
	}
	if err := tt.Click("外观"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if !tt.HasText("配色方案") {
		t.Fatalf("appearance pane missing 配色方案: %v", tt.Texts())
	}
	for _, preset := range []string{"墨蓝", "黛青", "松绿", "赭石", "紫檀", "石墨"} {
		if _, ok := tt.Access(preset); !ok {
			t.Fatalf("missing ink accent preset %q", preset)
		}
	}

	if err := tt.Click("深色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefColorScheme, ""); got != "dark" {
		t.Fatalf("color scheme pref = %q, want dark", got)
	}
	if len(applied) != 1 || applied[0] != mygo.ThemeDark {
		t.Fatalf("applied theme sources = %v, want [dark]", applied)
	}

	if err := tt.Click("黛青"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefAccent, ""); got != "#2f5d62" {
		t.Fatalf("accent pref = %q, want #2f5d62", got)
	}
}

func TestSettingsKitHelpersAndMarginColor(t *testing.T) {
	if got := marginColor(ui.LightTheme()); got != ui.Hex("#f3f2ee") {
		t.Fatalf("light marginColor = %v", got)
	}
	if got := marginColor(ui.DarkTheme()); got != ui.Hex("#1c1e23") {
		t.Fatalf("dark marginColor = %v", got)
	}

	a := prefsTestApp(t)
	sw := true
	tt := ui.NewTester(func(c *ui.Context) {
		a.settingsHead(c, "标题", "副标题说明")
		a.settingsCap(c, "分组", func() {
			ui.Text(c, "16 个").FontSize(12)
		})
		a.settingsCard(c, func() {
			a.settingsRow(c, "行标签", "行说明", func() {
				ui.Text(c, "右侧控件")
			})
			a.settingsRowSep(c)
			a.settingsSwitchRow(c, "kit.sw", "开关行", "", &sw)
			a.settingsRowSep(c)
			a.settingsStackRow(c, "堆叠行", "上方标签", func() {
				ui.Text(c, "下方内容")
			})
		})
	}, 600, 400)
	tt.Frame()

	for _, want := range []string{"标题", "副标题说明", "分组", "16 个", "行标签", "行说明", "右侧控件", "开关行", "堆叠行", "上方标签", "下方内容"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in kit render: %v", want, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "开关行"); !ok {
		t.Fatal("settingsSwitchRow did not emit RoleSwitch")
	}
}

func TestWP1Screenshots(t *testing.T) {
	if os.Getenv("GOTERO_WP1_SHOTS") == "" {
		t.Skip("set GOTERO_WP1_SHOTS=1 to write WP-1 verification screenshots")
	}
	outDir := uxShotsOutDir(t)

	a := prefsTestApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()

	a.set.pane = paneGeneral
	tt := uxNewTester(a.settingsView, 760, 560)
	settle(tt, 2)
	if err := tt.Click("常规"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	uxWriteShot(t, tt, outDir, "wp1-general-light.png")

	tt.SetDark(true)
	settle(tt, 2)
	uxWriteShot(t, tt, outDir, "wp1-general-dark.png")

	tt.SetDark(false)
	if err := tt.Click("引用"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	uxWriteShot(t, tt, outDir, "wp1-cite-light.png")
}
