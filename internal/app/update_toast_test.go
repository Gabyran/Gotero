package app

import (
	"context"
	"errors"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func updateProbeView(a *App) func() {
	return func() {
		a.useTheme()
		a.langScope(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Align(s.Center), s.Padding(0, 10)).Children(func() {
					ui.Spacer()
					a.updatePill()
				})
			})
			a.updateToast()
		})
	}
}

func updateSettle(a *App, tt *ui.Tester) {
	for range 3 {
		drainV1UI(a)
		tt.Advance(350 * time.Millisecond)
	}
}

func TestUpdatePillAndChangelogModal(t *testing.T) {
	sampleNotes := "### 阅读模式与双语对照\n- **PDF 原生重排阅读模式**：还原标题、段落与图表原图裁切。\n\n### 性能与体验\n- 优化扫描版 PDF 解码与下采样缓存，显著降低内存占用。"
	releaseDate := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)

	progressReady := make(chan struct{})
	releaseInstall := make(chan struct{})

	a := newV1App(t)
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

	tt := newV1Tester(t, updateProbeView(a), 900, 700)
	updateSettle(a, tt)
	if tt.HasText("更新") {
		t.Fatalf("pill shown before any update was found: %v", tt.Texts())
	}

	if err := a.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	updateSettle(a, tt)
	pill, ok := tt.Find("更新")
	if !ok {
		t.Fatalf("missing '更新' pill; texts=%v", tt.Texts())
	}
	if pill.Y < 0 || pill.Y+pill.H > 34 || pill.X < 700 {
		t.Fatalf("update pill bounds unexpected: %+v", pill)
	}
	if tt.FrameRequested() {
		t.Fatal("idle pill keeps asking for frames")
	}

	if err := tt.Click("更新"); err != nil {
		t.Fatalf("click 更新 pill: %v", err)
	}
	updateSettle(a, tt)
	if !a.updater().ChangelogModalOpen() {
		t.Fatal("pill click did not open the changelog modal")
	}
	if px := tt.Image().RGBAAt(8, 600); px.R > 200 && px.G > 200 && px.B > 200 {
		t.Fatalf("expected dimmed backdrop when modal is open, got #%02x%02x%02x", px.R, px.G, px.B)
	}
	for _, want := range []string{"更新至 v0.1.0-beta.4", "测试版", "v0.1.0-beta.4", "2026-12-05 发布", "跳过此版本", "3 天后再提醒", "稍后", "下载并安装"} {
		if !tt.HasText(want) {
			t.Fatalf("changelog modal missing %q; texts=%v", want, tt.Texts())
		}
	}

	tt.SetDark(true)
	updateSettle(a, tt)
	if px := tt.Image().RGBAAt(450, 350); px.R > 90 {
		t.Fatalf("modal stayed light in dark mode: #%02x%02x%02x", px.R, px.G, px.B)
	}
	tt.SetDark(false)
	updateSettle(a, tt)

	if err := tt.Click("下载并安装"); err != nil {
		t.Fatalf("click 下载并安装: %v", err)
	}
	<-progressReady
	waitUntil(t, 2*time.Second, func() bool {
		sn := a.updater().snapshot()
		return sn.Status == updateDownloading && sn.Progress > 0
	})
	updateSettle(a, tt)
	for _, want := range []string{"正在下载 v0.1.0-beta.4", "正在下载更新包… 43%", "后台继续下载", "下载中 43%"} {
		if !tt.HasText(want) {
			t.Fatalf("downloading state missing %q; texts=%v", want, tt.Texts())
		}
	}

	if err := tt.Click("后台继续下载"); err != nil {
		t.Fatalf("click 后台继续下载: %v", err)
	}
	updateSettle(a, tt)
	if a.updater().ChangelogModalOpen() {
		t.Fatal("expected changelog modal closed after 后台继续下载")
	}
	if tt.HasText("正在下载更新包… 43%") || !tt.HasText("下载中 43%") {
		t.Fatalf("pill should remain while downloading in background; texts=%v", tt.Texts())
	}

	close(releaseInstall)
	waitUntil(t, 2*time.Second, func() bool {
		return a.updater().snapshot().Status == updateReadyToRelaunch
	})
	updateSettle(a, tt)
	if !tt.HasText("重启更新") {
		t.Fatalf("pill should show '重启更新'; texts=%v", tt.Texts())
	}
	if err := tt.Click("重启更新"); err != nil {
		t.Fatalf("click 重启更新 pill: %v", err)
	}
	updateSettle(a, tt)
	for _, want := range []string{"v0.1.0-beta.4 已就绪", "重启后生效", "立即重启以应用更新"} {
		if !tt.HasText(want) {
			t.Fatalf("ready modal missing %q; texts=%v", want, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	updateSettle(a, tt)
	if a.updater().ChangelogModalOpen() || tt.HasText("立即重启以应用更新") {
		t.Fatalf("Escape did not close the modal; texts=%v", tt.Texts())
	}
	if err := tt.Click("重启更新"); err != nil {
		t.Fatal(err)
	}
	updateSettle(a, tt)
	if err := tt.Click("立即重启以应用更新"); err != nil {
		t.Fatalf("click 立即重启以应用更新: %v", err)
	}
	if backend.relaunchHits.Load() != 1 {
		t.Fatalf("relaunchHits = %d, want 1", backend.relaunchHits.Load())
	}
}

func TestUpdatePillSnoozeAndSkipPersistence(t *testing.T) {
	now := time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC)

	a := newV1App(t)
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
	tt := newV1Tester(t, updateProbeView(a), 900, 700)
	updateSettle(a, tt)

	if err := tt.Click("更新"); err != nil {
		t.Fatalf("click 更新: %v", err)
	}
	updateSettle(a, tt)
	if err := tt.Click("3 天后再提醒"); err != nil {
		t.Fatalf("click 3 天后再提醒: %v", err)
	}
	updateSettle(a, tt)

	if u.PillVisible() || tt.HasText("更新") {
		t.Fatalf("pill should be hidden after 3-day snooze; texts=%v", tt.Texts())
	}
	if a.st.Pref(prefUpdatesSnoozedVersion, "") != "0.2.0" {
		t.Fatalf("snoozed version pref = %q, want 0.2.0", a.st.Pref(prefUpdatesSnoozedVersion, ""))
	}

	now = now.Add(48 * time.Hour)
	if u.PillVisible() {
		t.Fatal("pill should stay hidden within 3-day snooze window")
	}
	now = now.Add(25 * time.Hour)
	if !u.PillVisible() {
		t.Fatal("pill should reappear after 3-day snooze expires")
	}

	u.OpenChangelogModal()
	updateSettle(a, tt)
	if err := tt.Click("跳过此版本"); err != nil {
		t.Fatalf("click 跳过此版本: %v", err)
	}
	updateSettle(a, tt)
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
	updateSettle(a, tt)
	if !u.PillVisible() || !tt.HasText("更新") {
		t.Fatalf("pill should reappear for newer version 0.3.0; texts=%v", tt.Texts())
	}
}

func TestUpdatePillErrorRetryFlow(t *testing.T) {
	a := newV1App(t)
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

	tt := newV1Tester(t, updateProbeView(a), 900, 700)
	updateSettle(a, tt)

	if !tt.HasText("更新失败") {
		t.Fatalf("expected '更新失败' pill after failed install; texts=%v", tt.Texts())
	}
	if err := tt.Click("更新失败"); err != nil {
		t.Fatalf("click 更新失败 pill: %v", err)
	}
	updateSettle(a, tt)
	if !tt.HasText("network timeout") || !tt.HasText("重试") {
		t.Fatalf("error modal missing error message or retry button; texts=%v", tt.Texts())
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click 重试: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return a.updater().snapshot().Status == updateReadyToRelaunch
	})
	updateSettle(a, tt)
	if !tt.HasText("立即重启以应用更新") {
		t.Fatalf("expected ready state after retry; texts=%v", tt.Texts())
	}
}
