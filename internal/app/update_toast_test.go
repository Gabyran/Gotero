package app

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func saveWP5Shot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	img := tt.Image()
	if img == nil {
		t.Fatalf("%s: nil image", name)
	}
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir screenshots: %v", err)
	}
	p := filepath.Join(dir, name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create %s: %v", p, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", p, err)
	}
}

func TestWP5AboutWindowStatesAndTheme(t *testing.T) {
	// 1. Available update state (light + dark).
	a := testApp(t)
	a.setUpdaterBackend(&mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.2.0",
				Notes:   "• 优化阅读器批注工具栏与深色纸面对比度\n• 修复合并重复条目字段对比布局",
			}, nil
		},
	})
	if err := a.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.aboutView, 480, 410)
	tt.SetScale(2)
	tt.Frame()

	for _, want := range []string{"gotero", "版本 " + appVersion(), "软件更新", "发现新版本 v0.2.0", "下载并安装", "自动检查更新", "接收测试版（Beta）"} {
		if !tt.HasText(want) {
			t.Fatalf("about available missing %q; texts=%v", want, tt.Texts())
		}
	}
	// Verify Marginalia styledTheme is applied (background pixel at (4,4) matches marginLight.Paper #fbfbf9, not pure #ffffff).
	lightImg := tt.Image()
	bgPx := lightImg.RGBAAt(4, 4)
	if bgPx.R != marginLight.Paper.R || bgPx.G != marginLight.Paper.G || bgPx.B != marginLight.Paper.B {
		t.Fatalf("about light background = #%02x%02x%02x, want marginLight.Paper #%02x%02x%02x",
			bgPx.R, bgPx.G, bgPx.B, marginLight.Paper.R, marginLight.Paper.G, marginLight.Paper.B)
	}
	saveWP5Shot(t, tt, "p7-wp5-about-light.png")

	tt.SetDark(true)
	tt.Frame()
	darkImg := tt.Image()
	dbgPx := darkImg.RGBAAt(4, 4)
	if dbgPx.R != marginDark.Paper.R || dbgPx.G != marginDark.Paper.G || dbgPx.B != marginDark.Paper.B {
		t.Fatalf("about dark background = #%02x%02x%02x, want marginDark.Paper #%02x%02x%02x",
			dbgPx.R, dbgPx.G, dbgPx.B, marginDark.Paper.R, marginDark.Paper.G, marginDark.Paper.B)
	}
	saveWP5Shot(t, tt, "p7-wp5-about-dark.png")

	// 2. Error state.
	tt.SetDark(false)
	a.setUpdaterBackend(&mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return nil, errors.New("dial tcp: connection refused")
		},
	})
	_ = a.updater().Check(context.Background())
	tt.Frame()
	for _, want := range []string{"更新未能完成：", "重试"} {
		if !tt.HasText(want) {
			t.Fatalf("about error missing %q; texts=%v", want, tt.Texts())
		}
	}
	saveWP5Shot(t, tt, "p7-wp5-about-err.png")

	// 3. Dev / unconfigured state.
	a.setUpdaterBackend(&mockUpdateBackend{enabled: false})
	tt.Frame()
	for _, want := range []string{"开发版", "当前构建未启用自动更新", "开发或本地构建未配置签名更新源。"} {
		if !tt.HasText(want) {
			t.Fatalf("about dev missing %q; texts=%v", want, tt.Texts())
		}
	}
	saveWP5Shot(t, tt, "p7-wp5-about-dev.png")
}

func TestWP5MergePanePopulatedAndEmpty(t *testing.T) {
	// Populated merge pane (light + dark).
	a, _ := mergeApp(t)
	a.goNav("duplicates")
	tt := ui.NewTester(a.view, 1240, 780)
	tt.SetScale(2)
	tt.Frame()

	for _, want := range []string{"合并重复", "2 个重复条目", "主条目", "保留", "字段", "合并 2 个条目"} {
		if !tt.HasText(want) {
			t.Fatalf("merge populated missing %q; texts=%v", want, tt.Texts())
		}
	}
	saveWP5Shot(t, tt, "p7-wp5-merge-light.png")

	tt.SetDark(true)
	tt.Frame()
	saveWP5Shot(t, tt, "p7-wp5-merge-dark.png")

	// Merge items -> transitions to empty duplicates state.
	tt.SetDark(false)
	tt.Frame()
	if err := tt.Click("合并 2 个条目"); err != nil {
		t.Fatalf("click merge: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"没有重复条目", "当前文库中没有检测到重复条目。"} {
		if !tt.HasText(want) {
			t.Fatalf("merge empty missing %q; texts=%v", want, tt.Texts())
		}
	}
	saveWP5Shot(t, tt, "p7-wp5-merge-empty.png")
}

func TestWP5UpdateToastMainWindow(t *testing.T) {
	oldSplit, oldStacked := splitPct, splitStackedPct
	t.Cleanup(func() { splitPct, splitStackedPct = oldSplit, oldStacked })

	// 1. Toast renders in bottom-right, triggers openAbout on "查看并更新".
	a, _, _ := uxFixtureApp(t)
	a.setUpdaterBackend(&mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.2.0",
				Notes:   "• 优化阅读器与弹窗视觉细节\n• 提升大型文库启动速度",
			}, nil
		},
	})
	if err := a.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	opened := 0
	a.updater().setOpenAbout(func() { opened++ })

	tt := ui.NewTester(a.rootView, 1400, 800)
	tt.SetScale(2)
	settle(tt, 3)

	for _, want := range []string{"发现新版本 v0.2.0", "优化阅读器与弹窗视觉细节", "稍后", "查看并更新"} {
		if !tt.HasText(want) {
			t.Fatalf("update toast missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Verify toast buttons sit in the bottom-right corner above statusbar (Y in [650, 774], X > 1000).
	openInfo, ok := tt.Find("查看并更新")
	if !ok {
		t.Fatal("missing '查看并更新' bounds")
	}
	if openInfo.X < 1000 || openInfo.Y < 650 || openInfo.Y+openInfo.H > 774 {
		t.Fatalf("update toast button bounds unexpected: %+v", openInfo)
	}

	saveWP5Shot(t, tt, "p7-wp5-toast-light.png")

	tt.SetDark(true)
	settle(tt, 2)
	saveWP5Shot(t, tt, "p7-wp5-toast-dark.png")

	tt.SetDark(false)
	settle(tt, 2)
	if err := tt.Click("查看并更新"); err != nil {
		t.Fatalf("click 查看并更新: %v", err)
	}
	tt.Frame()
	if opened != 1 {
		t.Fatalf("openAbout called %d times, want 1", opened)
	}
	if tt.HasText("查看并更新") || tt.HasText("稍后") {
		t.Fatalf("toast should dismiss after clicking 查看并更新")
	}

	// 2. Clicking "稍后" suppresses toast for the rest of the session.
	b, _, _ := uxFixtureApp(t)
	b.setUpdaterBackend(&mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.2.0",
				Notes:   "• 修复已知问题",
			}, nil
		},
	})
	if err := b.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	tt2 := ui.NewTester(b.rootView, 1400, 800)
	settle(tt2, 3)
	if err := tt2.Click("稍后"); err != nil {
		t.Fatalf("click 稍后: %v", err)
	}
	tt2.Frame()
	tt2.Frame()
	if tt2.HasText("查看并更新") || tt2.HasText("发现新版本 v0.2.0") {
		t.Fatalf("toast should remain dismissed for the session; texts=%v", tt2.Texts())
	}
	if !b.updater().toastIsDismissed() {
		t.Fatal("expected toastIsDismissed() == true")
	}
}

func TestUpdateToastShowsInReaderTab(t *testing.T) {
	a, ids := tabsApp(t, 1)
	a.setUpdaterBackend(&mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{Version: "0.2.0", Notes: "• 修了几处阅读器问题"}, nil
		},
	})
	if err := a.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.rootView, 1240, 800)
	tt.Frame()
	a.openTab(ids[0])
	settle(tt, 20)
	if a.tabs().cur == nil || a.tabs().cur.r == nil {
		t.Fatal("reader tab not active")
	}
	if !tt.HasText("发现新版本 v0.2.0") || !tt.HasText("查看并更新") {
		t.Fatalf("update toast missing in reader tab: %v", tt.Texts())
	}
	if err := tt.Click("稍后"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if tt.HasText("查看并更新") {
		t.Fatal("toast stayed after 稍后")
	}
}
