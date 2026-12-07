package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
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
	a, item, att := heatTestApp(t)
	heatSeedPages(t, a, att, 60, 200, func(page int) int {
		switch page {
		case 41:
			return 260
		case 40, 42:
			return 240
		}
		return 20
	})
	d, err := a.st.Detail(item)
	if err != nil {
		t.Fatal(err)
	}
	d.Attachments = []store.Child{{ID: att, Title: "paper.pdf"}}
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.Column().Style(s.Width(360), s.Padding(12)).Children(func() {
				a.heatInfoRow(ui.LightTheme(), d)
			})
		})
	}, 420, 400)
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

func TestHeatClearRemovesReadingTime(t *testing.T) {
	a, first, firstAtt := heatTestApp(t)
	second, err := a.st.CreateItem("journalArticle", 0)
	if err != nil {
		t.Fatal(err)
	}
	attPath := filepath.Join(t.TempDir(), "second.pdf")
	if err := os.WriteFile(attPath, []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	secondAtt, err := a.st.AddAttachment(second, attPath, false)
	if err != nil {
		t.Fatal(err)
	}
	heatSeedPages(t, a, firstAtt, 10, 100, func(int) int { return 30 })
	heatSeedPages(t, a, secondAtt, 10, 100, func(int) int { return 30 })
	a.reload()
	a.loadHeat(a.sig().items.Peek())

	a.heatClear([]int64{first, second})
	for _, id := range []int64{firstAtt, secondAtt} {
		if _, ok := a.st.ReadTimeDetail(id); ok {
			t.Fatalf("attachment %d 还留着阅读时长", id)
		}
	}
	if h := a.heatOf(first); h.Secs != 0 {
		t.Fatalf("item %d 还留着热度 %+v", first, h)
	}
}

func TestHeatScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_HEAT_SHOTS") == "" {
		t.Skip("set GOTERO_HEAT_SHOTS=1 to write screenshots")
	}
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	a, _, _ := heatTestApp(t)
	view := func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(8)).Children(a.heatSettings)
			})
		})
	}
	st := newV1Tester(t, view, 820, 900)
	st.SetScale(2)
	st.Frame()
	var buf bytes.Buffer
	_ = png.Encode(&buf, st.Image())
	_ = os.WriteFile(filepath.Join(dir, "heat-settings.png"), buf.Bytes(), 0o644)
	st.SetDark(true)
	st.Frame()
	buf.Reset()
	_ = png.Encode(&buf, st.Image())
	_ = os.WriteFile(filepath.Join(dir, "heat-settings-dark.png"), buf.Bytes(), 0o644)
}

func TestHeatSettingsPane(t *testing.T) {
	a, _, att := heatTestApp(t)
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(8)).Children(a.heatSettings)
			})
		})
	}, 820, 1200)
	tt.Frame()
	for _, want := range []string{"记录每页读了多久", "朱砂", "淡", "标准", "浓", "Historia del Pensamiento sobre Traducción"} {
		if !tt.HasText(want) {
			t.Fatalf("设置里没有 %q：%v", want, tt.Texts())
		}
	}
	if err := tt.Click("苔绿"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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
	if err := tt.Click("恢复默认"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.heatColorSpec() != "mark" || a.heatStrength() != heatStrengthDefault {
		t.Fatalf("点恢复默认后 = %q %d", a.heatColorSpec(), a.heatStrength())
	}

	if err := a.st.AddReadTime(store.ReadTimeWrite{Item: att, Kind: store.ReadTimeKindPDF, Unit: 2, Total: 10, Day: "2024-05-01", Secs: 600}); err != nil {
		t.Fatal(err)
	}
	bumpRev(a.heatUse().rev)
	tt.Frame()
	if !tt.HasText("清除全部阅读时长") {
		t.Fatalf("没显示清除按钮：%v", tt.Texts())
	}
	if err := tt.Click("记录每页读了多久，在标题背景画出整条阅读热力图"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.heatEnabled() {
		t.Fatal("点复选框没关掉阅读热度")
	}
	if err := tt.Click("记录每页读了多久，在标题背景画出整条阅读热力图"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.heatEnabled() {
		t.Fatal("再点一次没打开")
	}
	if err := tt.Click("清除全部阅读时长"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if items, _ := a.st.ReadTimeTotal(); items != 0 {
		t.Fatalf("%d 个条目还留着记录", items)
	}
}
