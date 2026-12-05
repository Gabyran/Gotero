package app

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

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
				Notes:   "### 阅读器与界面\n- **批注工具栏**：优化阅读器批注工具栏与深色纸面对比度\n- 修复合并重复条目字段对比布局",
			}, nil
		},
	})
	if err := a.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.aboutView, 480, 460)
	tt.SetScale(2)
	tt.Frame()

	for _, want := range []string{"gotero", "版本 " + appVersion(), "软件更新", "发现新版本 v0.2.0", "下载并安装", "自动检查更新", "接收测试版（Beta）", "阅读器与界面"} {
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

func TestUpdatePillAndChangelogModalMainWindow(t *testing.T) {
	oldSplit, oldStacked := splitPct, splitStackedPct
	t.Cleanup(func() { splitPct, splitStackedPct = oldSplit, oldStacked })

	sampleNotes := "### 阅读模式与双语对照\n- **PDF 原生重排阅读模式**：还原标题、段落与图表原图裁切。\n- **沉浸式双语对照**：译文插在原文正下方并支持本地缓存。\n\n### 性能与体验\n- 优化扫描版 PDF 解码与下采样缓存，显著降低内存占用。"
	releaseDate := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)

	progressReady := make(chan struct{})
	releaseInstall := make(chan struct{})

	a, _, _ := uxFixtureApp(t)
	backend := &mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.1.0-beta.4",
				Notes:   sampleNotes,
				Date:    releaseDate,
				Install: func(_ context.Context, progress func(downloaded, total int64)) error {
					progress(13*1024*1024, 30*1024*1024)
					close(progressReady)
					<-releaseInstall
					progress(30*1024*1024, 30*1024*1024)
					return nil
				},
			}, nil
		},
	}
	a.setUpdaterBackend(backend)
	if err := a.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.rootView, 1400, 800)
	tt.SetScale(2)
	settle(tt, 3)

	// 1. Pill renders in the top-right tab strip (Y < 34, X > 1200) with no bottom-right floating toast.
	pillInfo, ok := tt.Find("更新")
	if !ok {
		t.Fatalf("missing top-bar '更新' pill; texts=%v", tt.Texts())
	}
	if pillInfo.Y < 0 || pillInfo.Y+pillInfo.H > 34 || pillInfo.X < 1200 {
		t.Fatalf("update pill bounds unexpected (want top-right tab strip): %+v", pillInfo)
	}
	if tt.HasText("查看并更新") {
		t.Fatalf("legacy bottom-right toast should not render")
	}
	saveWP5Shot(t, tt, "update-pill-light.png")

	tt.SetDark(true)
	settle(tt, 2)
	saveWP5Shot(t, tt, "update-pill-dark.png")
	tt.SetDark(false)
	settle(tt, 2)

	// 2. Clicking the top-bar pill opens the centered Changelog preview modal.
	if err := tt.Click("更新"); err != nil {
		t.Fatalf("click 更新 pill: %v", err)
	}
	tt.Advance(350 * time.Millisecond)
	settle(tt, 3)

	// Verify backdrop dim actually darkened the top-left corner pixel (proving modal enter transition completed to opacity=1).
	modalImg := tt.Image()
	dimPx := modalImg.RGBAAt(8, 8)
	if dimPx.R > 200 && dimPx.G > 200 && dimPx.B > 200 {
		t.Fatalf("expected dimmed backdrop at (8,8) when modal is open, got #%02x%02x%02x", dimPx.R, dimPx.G, dimPx.B)
	}

	for _, want := range []string{
		"更新至 v0.1.0-beta.4",
		"测试版",
		"v0.1.0-beta.4",
		"阅读模式与双语对照",
		"PDF 原生重排阅读模式",
		"性能与体验",
		"跳过此版本",
		"3 天后再提醒",
		"稍后",
		"下载并安装",
	} {
		if !tt.HasText(want) {
			t.Fatalf("changelog modal missing %q; texts=%v", want, tt.Texts())
		}
	}
	saveWP5Shot(t, tt, "update-modal-light.png")

	tt.SetDark(true)
	tt.Advance(350 * time.Millisecond)
	settle(tt, 2)
	saveWP5Shot(t, tt, "update-modal-dark.png")
	tt.SetDark(false)
	tt.Advance(350 * time.Millisecond)
	settle(tt, 2)

	// 3. Clicking "下载并安装" shows progress in BOTH modal and top-bar pill; closing modal keeps pill progress visible.
	if err := tt.Click("下载并安装"); err != nil {
		t.Fatalf("click 下载并安装: %v", err)
	}
	<-progressReady
	waitUntil(t, 2*time.Second, func() bool {
		return a.updater().snapshot().Status == updateDownloading && a.updater().snapshot().Progress > 0
	})
	tt.Advance(350 * time.Millisecond)
	settle(tt, 3)

	if !tt.HasText("正在下载 v0.1.0-beta.4") || !tt.HasText("正在下载更新包… 43%") || !tt.HasText("后台继续下载") {
		t.Fatalf("downloading modal state missing expected text; texts=%v", tt.Texts())
	}
	if !tt.HasText("下载中 43%") {
		t.Fatalf("top-bar pill should mirror live download progress; texts=%v", tt.Texts())
	}
	saveWP5Shot(t, tt, "update-modal-downloading.png")

	if err := tt.Click("后台继续下载"); err != nil {
		t.Fatalf("click 后台继续下载: %v", err)
	}
	tt.Advance(350 * time.Millisecond)
	settle(tt, 3)
	if a.updater().ChangelogModalOpen() {
		t.Fatal("expected changelog modal closed after 后台继续下载")
	}
	if !tt.HasText("下载中 43%") {
		t.Fatalf("top-bar pill should remain visible while downloading in background; texts=%v", tt.Texts())
	}

	// 4. Download finishes -> top-bar pill switches to "重启更新"; clicking opens ready modal -> Relaunch.
	close(releaseInstall)
	waitUntil(t, 2*time.Second, func() bool {
		return a.updater().snapshot().Status == updateReadyToRelaunch
	})
	tt.Advance(350 * time.Millisecond)
	settle(tt, 3)

	if !tt.HasText("重启更新") {
		t.Fatalf("top-bar pill should show '重启更新'; texts=%v", tt.Texts())
	}
	if err := tt.Click("重启更新"); err != nil {
		t.Fatalf("click 重启更新 pill: %v", err)
	}
	tt.Advance(350 * time.Millisecond)
	settle(tt, 3)
	for _, want := range []string{"v0.1.0-beta.4 已就绪", "重启后生效", "立即重启以应用更新"} {
		if !tt.HasText(want) {
			t.Fatalf("ready modal missing %q; texts=%v", want, tt.Texts())
		}
	}
	saveWP5Shot(t, tt, "update-modal-ready.png")

	if err := tt.Click("立即重启以应用更新"); err != nil {
		t.Fatalf("click 立即重启以应用更新: %v", err)
	}
	if backend.relaunchHits.Load() != 1 {
		t.Fatalf("relaunchHits = %d, want 1", backend.relaunchHits.Load())
	}
}

func TestUpdatePillSnoozeAndSkipPersistence(t *testing.T) {
	now := time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC)

	// 1. Snooze for 3 days hides pill until 72h elapse OR a newer version arrives.
	a, _, _ := uxFixtureApp(t)
	u := a.updater()
	u.now = func() time.Time { return now }

	curCand := &updateCandidate{Version: "0.2.0", Notes: "- 性能优化"}
	a.setUpdaterBackend(&mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return curCand, nil
		},
	})
	if err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.rootView, 1400, 800)
	settle(tt, 3)

	if err := tt.Click("更新"); err != nil {
		t.Fatalf("click 更新: %v", err)
	}
	settle(tt, 2)
	if err := tt.Click("3 天后再提醒"); err != nil {
		t.Fatalf("click 3 天后再提醒: %v", err)
	}
	settle(tt, 2)

	if u.PillVisible() || tt.HasText("更新") {
		t.Fatalf("pill should be hidden after 3-day snooze; texts=%v", tt.Texts())
	}
	if a.st.Pref(prefUpdatesSnoozedVersion, "") != "0.2.0" {
		t.Fatalf("snoozed version pref = %q, want 0.2.0", a.st.Pref(prefUpdatesSnoozedVersion, ""))
	}

	// Still hidden after 2 days.
	now = now.Add(48 * time.Hour)
	if u.PillVisible() {
		t.Fatal("pill should stay hidden within 3-day snooze window")
	}

	// Reappears after 3 days.
	now = now.Add(25 * time.Hour)
	if !u.PillVisible() {
		t.Fatal("pill should reappear after 3-day snooze expires")
	}

	// 2. Skip this version hides 0.2.0 permanently, but 0.3.0 reappears immediately.
	u.OpenChangelogModal()
	settle(tt, 2)
	if err := tt.Click("跳过此版本"); err != nil {
		t.Fatalf("click 跳过此版本: %v", err)
	}
	settle(tt, 2)
	if u.PillVisible() {
		t.Fatal("pill should be hidden for skipped version 0.2.0")
	}
	if a.st.Pref(prefUpdatesSkippedVersion, "") != "0.2.0" {
		t.Fatalf("skipped version pref = %q, want 0.2.0", a.st.Pref(prefUpdatesSkippedVersion, ""))
	}

	curCand = &updateCandidate{Version: "0.3.0", Notes: "- 全新功能"}
	if err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !u.PillVisible() || !tt.HasText("更新") {
		t.Fatalf("pill should reappear for newer version 0.3.0; texts=%v", tt.Texts())
	}
}

func TestUpdatePillAndModalInReaderTab(t *testing.T) {
	a, ids := tabsApp(t, 1)
	a.setUpdaterBackend(&mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.2.0",
				Notes:   "### 阅读器\n- 修了几处阅读器问题",
			}, nil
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
	pillInfo, ok := tt.Find("更新")
	if !ok {
		t.Fatalf("top-bar update pill missing in reader tab: %v", tt.Texts())
	}
	if pillInfo.Y+pillInfo.H > 34 || pillInfo.X < 1000 {
		t.Fatalf("reader tab update pill bounds unexpected: %+v", pillInfo)
	}
	if err := tt.Click("更新"); err != nil {
		t.Fatalf("click 更新 in reader tab: %v", err)
	}
	settle(tt, 3)
	if !tt.HasText("更新至 v0.2.0") || !tt.HasText("修了几处阅读器问题") {
		t.Fatalf("changelog modal missing in reader tab: %v", tt.Texts())
	}
	if err := tt.Click("稍后"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if tt.HasText("更新至 v0.2.0") {
		t.Fatal("modal stayed open after clicking 稍后")
	}
	// Pill stays calmly anchored in top bar even after closing modal with "稍后".
	if !tt.HasText("更新") {
		t.Fatal("top-bar pill should remain visible after closing modal with 稍后")
	}
}

func TestUpdatePillErrorRetryFlow(t *testing.T) {
	a, _, _ := uxFixtureApp(t)
	attempts := 0
	a.setUpdaterBackend(&mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.2.0",
				Notes:   "- 修复问题",
				Install: func(context.Context, func(downloaded, total int64)) error {
					attempts++
					if attempts == 1 {
						return errors.New("network timeout")
					}
					return nil
				},
			}, nil
		},
	})
	if err := a.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = a.updater().Install(context.Background())

	tt := ui.NewTester(a.rootView, 1400, 800)
	settle(tt, 3)

	if !tt.HasText("更新失败") {
		t.Fatalf("expected '更新失败' pill after failed install; texts=%v", tt.Texts())
	}
	if err := tt.Click("更新失败"); err != nil {
		t.Fatalf("click 更新失败 pill: %v", err)
	}
	settle(tt, 2)
	if !tt.HasText("network timeout") || !tt.HasText("重试") {
		t.Fatalf("error modal missing error message or retry button; texts=%v", tt.Texts())
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click 重试: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return a.updater().snapshot().Status == updateReadyToRelaunch
	})
	settle(tt, 3)
	if !tt.HasText("立即重启以应用更新") {
		t.Fatalf("expected ready state after retry; texts=%v", tt.Texts())
	}
}
