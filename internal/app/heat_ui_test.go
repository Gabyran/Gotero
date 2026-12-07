//go:build mygo_v0_pending

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func heatSeedPages(t *testing.T, a *App, att int64, pages, total int, weight func(page int) int) {
	t.Helper()
	for page := 1; page <= pages; page++ {
		secs := weight(page)
		if secs <= 0 {
			continue
		}
		if err := a.st.AddReadTime(store.ReadTimeWrite{Item: att, Kind: store.ReadTimeKindPDF, Unit: page, Total: total, Day: "2024-05-01", Secs: secs}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHeatInfoRowOpensChart(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	item := f.item["ITEMAAAA"]
	att := progressAttachment(t, a, item, "HEAT0001", "application/pdf")
	heatSeedPages(t, a, att, 60, 200, func(page int) int {
		switch page {
		case 41:
			return 260
		case 40, 42:
			return 240
		}
		return 20
	})
	a.loadChildren()
	a.loadHeat(a.items)
	tt := ui.NewTester(a.view, 1240, 1500)
	tt.Frame()
	if err := tt.Click("Arco de la niebla"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("阅读时长") {
		t.Fatalf("信息栏没有阅读时长：%v", tt.Texts())
	}
	if !tt.HasText("最久是在第 41 页") {
		t.Fatalf("没写最久的那页：%v", tt.Texts())
	}
	if err := tt.Click("阅读时长详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("第 1 页") || !tt.HasText("第 200 页") {
		t.Fatalf("柱状图没出来：%v", tt.Texts())
	}
	if a.heatUse().openID != item {
		t.Fatalf("展开状态 %d", a.heatUse().openID)
	}
	if err := tt.Click("阅读时长详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("第 1 页") && tt.HasText("第 200 页") {
		t.Fatal("再点一次没收起")
	}
}

func TestHeatMenuClearsReadingTime(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	first := f.item["ITEMAAAA"]
	second := f.item["ITEMBBBB"]
	firstAtt := progressAttachment(t, a, first, "HEATA001", "application/pdf")
	secondAtt := progressAttachment(t, a, second, "HEATB001", "application/pdf")
	heatSeedPages(t, a, firstAtt, 10, 100, func(int) int { return 30 })
	heatSeedPages(t, a, secondAtt, 10, 100, func(int) int { return 30 })
	a.reload()
	f.tt.Frame()

	f.click("Arco de la niebla")
	f.clickWith(ui.Shift, "Bajo la niebla")
	if a.lib.chosen.Len() < 2 {
		t.Fatalf("多选失败 %d", a.lib.chosen.Len())
	}
	f.rightClick("Bajo la niebla")
	if err := f.tt.ChooseMenuItem("阅读进度", "清除阅读时长"); err != nil {
		t.Fatalf("%v %v", err, f.tt.Texts())
	}
	a.settle()
	f.tt.Frame()
	for _, id := range []int64{firstAtt, secondAtt} {
		if _, ok := a.st.ReadTimeDetail(id); ok {
			t.Fatalf("attachment %d 还留着阅读时长", id)
		}
	}
	if h := a.heatOf(first); h.Secs != 0 {
		t.Fatalf("item %d 还留着热度 %+v", first, h)
	}
}

func heatShotPDFReader(t *testing.T, a *App, key string) *nativeReader {
	t.Helper()
	r, _ := demoNative(t, 80)
	r.opts.App = a
	r.opts.Key = key
	r.opts.LibraryID = 1
	r.sideOpen = true
	return r
}

func TestHeatScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_HEAT_SHOTS") == "" {
		t.Skip("set GOTERO_HEAT_SHOTS=1 to write screenshots")
	}
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := newLibFixture(t)
	a := f.a
	item := f.item["ITEMAAAA"]
	att := progressAttachment(t, a, item, "HEAT0001", "application/pdf")
	heatSeedPages(t, a, att, 120, 200, func(page int) int {
		switch {
		case page >= 60 && page <= 80:
			return 260
		case page <= 20:
			return 40
		case page >= 150:
			return 15
		}
		return 5
	})
	second := f.item["ITEMCCCC"]
	secondAtt := progressAttachment(t, a, second, "HEAT0002", "application/epub+zip")
	for page := 1; page <= 40; page++ {
		kind := store.ReadTimeKindPDF
		if page > 400 {
			kind = store.ReadTimeKindChapter
		}
		if err := a.st.AddReadTime(store.ReadTimeWrite{Item: secondAtt, Kind: kind, Unit: page, Total: 520, Day: "2024-05-02", Secs: 20 + page}); err != nil {
			t.Fatal(err)
		}
	}
	a.loadChildren()
	a.loadHeat(a.items)
	tt := ui.NewTester(a.view, 1240, 1160)
	tt.SetScale(2)
	tt.Frame()
	if err := tt.Click("Arco de la niebla"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	writeShot(t, tt, filepath.Join(dir, "heat-list.png"))
	a.heatUse().openID = item
	tt.Frame()
	writeShot(t, tt, filepath.Join(dir, "heat-list-chart.png"))
	tt.SetDark(true)
	tt.Frame()
	writeShot(t, tt, filepath.Join(dir, "heat-list-dark.png"))
	tt.SetDark(false)
	tt.Frame()

	r := heatShotPDFReader(t, a, "HEAT0001")
	rt := ui.NewTester(r.view, 1240, 900)
	settle(rt, 10)
	writeShot(t, rt, filepath.Join(dir, "heat-reader.png"))
	rt.SetDark(true)
	settle(rt, 4)
	writeShot(t, rt, filepath.Join(dir, "heat-reader-dark.png"))

	if err := tt.Click("Discurso de la lluvia"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	writeShot(t, tt, filepath.Join(dir, "heat-list-mark.png"))
	tt.SetDark(true)
	tt.Frame()
	writeShot(t, tt, filepath.Join(dir, "heat-list-mark-dark.png"))
	tt.SetDark(false)

	a.set.pane = paneReader
	st := ui.NewTester(a.settingsView, 820, 900)
	st.SetScale(2)
	st.Frame()
	writeShot(t, st, filepath.Join(dir, "heat-settings.png"))
	st.SetDark(true)
	st.Frame()
	writeShot(t, st, filepath.Join(dir, "heat-settings-dark.png"))
}

func TestHeatSettingsPane(t *testing.T) {
	a := testApp(t)
	a.openPluginPage(builtinPluginKey("heat"))
	tt := ui.NewTester(a.settingsView, 820, 1200)
	tt.Frame()
	for _, want := range []string{"阅读热度", "启用 阅读热度", "热力图颜色", "热力图浓淡", "只记在这台电脑，不上传也不同步；窗口不在前台或一分钟没动就不计时。"} {
		if !tt.HasText(want) {
			t.Fatalf("设置里没有 %q：%v", want, tt.Texts())
		}
	}
	if err := tt.Click("苔绿"); err != nil {
		t.Fatal(err)
	}
	if a.heatColorSpec() != "moss" {
		t.Fatalf("点苔绿预设后颜色 = %q", a.heatColorSpec())
	}
	if err := tt.Click("浓"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.heatStrength() != 2 {
		t.Fatalf("点浓之后档位 = %d", a.heatStrength())
	}
	if err := tt.Click("恢复默认热力图颜色"); err != nil {
		t.Fatal(err)
	}
	if a.heatColorSpec() != "mark" || a.heatStrength() != heatStrengthDefault {
		t.Fatalf("点恢复默认后 = %q %d", a.heatColorSpec(), a.heatStrength())
	}

	att := progressAttachment(t, a, savedItemID(t, a, "ITEMAAAA"), "HEATSET01", "application/pdf")
	if err := a.st.AddReadTime(store.ReadTimeWrite{Item: att, Kind: store.ReadTimeKindPDF, Unit: 2, Total: 10, Day: "2024-05-01", Secs: 600}); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("现在记着 1 个条目") {
		t.Fatalf("没写清有多少记录：%v", tt.Texts())
	}
	a.heat.loaded = false
	if err := tt.Click("启用 阅读热度"); err != nil {
		t.Fatal(err)
	}
	if a.heatEnabled() {
		t.Fatal("点复选框没关掉阅读热度")
	}
	tt.Frame()
	if err := tt.Click("开启"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.heatEnabled() {
		t.Fatal("再点一次没打开")
	}
	if err := tt.Click("清除全部…"); err != nil {
		t.Fatal(err)
	}
	if items, _ := a.st.ReadTimeTotal(); items != 0 {
		t.Fatalf("%d 个条目还留着记录", items)
	}
}
