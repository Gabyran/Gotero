//go:build mygo_v0_pending

package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestAboutWindowUpdaterInteractiveFlow(t *testing.T) {
	a := testApp(t)
	checkGate := make(chan struct{})
	installGate := make(chan struct{})
	installFinish := make(chan struct{})

	backend := &mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			<-checkGate
			return &updateCandidate{
				Version: "0.1.1",
				Notes:   "支持签名增量更新",
				Install: func(_ context.Context, progress func(downloaded, total int64)) error {
					progress(45, 100)
					<-installGate
					progress(100, 100)
					close(installFinish)
					return nil
				},
			}, nil
		},
	}
	a.setUpdaterBackend(backend)

	tt := ui.NewTester(a.aboutView, 480, 410)
	tt.Frame()

	for _, want := range []string{"gotero", "版本 " + appVersion(), "软件更新", "尚未检查更新", "检查更新…", "自动检查更新", "接收测试版（Beta）", "AGPL-3.0"} {
		if !tt.HasText(want) {
			t.Fatalf("aboutView missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Toggle checkboxes and verify pref persistence.
	if err := tt.Click("自动检查更新"); err != nil {
		t.Fatalf("click autocheck: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref(prefUpdatesAutoCheck, ""); got != "false" {
		t.Fatalf("updates.autoCheck after click = %q, want false", got)
	}
	if err := tt.Click("接收测试版（Beta）"); err != nil {
		t.Fatalf("click prereleases: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref(prefUpdatesPrereleases, ""); got != "true" {
		t.Fatalf("updates.prereleases after click = %q, want true", got)
	}
	if !backend.Prereleases() {
		t.Fatal("expected backend prereleases=true after checkbox click")
	}

	// 1. Click "检查更新…" -> observe checking state -> complete to available.
	if err := tt.Click("检查更新…"); err != nil {
		t.Fatalf("click check updates: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return a.updater().snapshot().Status == updateChecking
	})
	tt.Frame()
	if !tt.HasText("正在检查更新…") {
		t.Fatalf("expected checking status text, got %v", tt.Texts())
	}

	close(checkGate)
	waitUntil(t, 2*time.Second, func() bool {
		return a.updater().snapshot().Status == updateAvailable
	})
	tt.Frame()
	if !tt.HasText("发现新版本 v0.1.1") || !tt.HasText("下载并安装") {
		t.Fatalf("expected available version & install button, got %v", tt.Texts())
	}

	// 2. Click "下载并安装" -> observe "正在下载 45%" -> complete to readyToRelaunch.
	if err := tt.Click("下载并安装"); err != nil {
		t.Fatalf("click install: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		snap := a.updater().snapshot()
		return snap.Status == updateDownloading && snap.Progress == 45
	})
	tt.Frame()
	if !tt.HasText("正在下载 45%") {
		t.Fatalf("expected downloading 45%% text, got %v", tt.Texts())
	}

	close(installGate)
	<-installFinish
	waitUntil(t, 2*time.Second, func() bool {
		return a.updater().snapshot().Status == updateReadyToRelaunch
	})
	tt.Frame()
	if !tt.HasText("立即重启以应用更新") {
		t.Fatalf("expected relaunch button, got %v", tt.Texts())
	}
	if backend.relaunchHits.Load() != 0 {
		t.Fatal("must not relaunch before clicking relaunch button")
	}

	// 3. Click "立即重启以应用更新" -> triggers Relaunch callback.
	if err := tt.Click("立即重启以应用更新"); err != nil {
		t.Fatalf("click relaunch: %v", err)
	}
	tt.Frame()
	if backend.relaunchHits.Load() != 1 {
		t.Fatalf("relaunch hits = %d, want 1", backend.relaunchHits.Load())
	}
}

func TestAboutWindowUpdaterUnconfiguredAndUpToDate(t *testing.T) {
	a := testApp(t)
	a.setUpdaterBackend(&mockUpdateBackend{enabled: false})
	tt := ui.NewTester(a.aboutView, 480, 410)
	tt.Frame()
	if !tt.HasText("当前构建未启用自动更新") {
		t.Fatalf("expected unconfigured status text, got %v", tt.Texts())
	}

	a.setUpdaterBackend(&mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) { return nil, nil },
	})
	tt.Frame()
	if err := tt.Click("检查更新…"); err != nil {
		t.Fatalf("click check: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return a.updater().snapshot().Status == updateUpToDate
	})
	tt.Frame()
	if !tt.HasText("当前已是最新版本") {
		t.Fatalf("expected up-to-date status text, got %v", tt.Texts())
	}
}

func TestUpdaterAutoDownloadFlowAndAboutToggle(t *testing.T) {
	a := testApp(t)
	installGate := make(chan struct{})
	var installHits atomic.Int32

	backend := &mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.1.3",
				Notes:   "自动下载验证",
				Install: func(_ context.Context, progress func(downloaded, total int64)) error {
					installHits.Add(1)
					progress(40, 100)
					<-installGate
					progress(100, 100)
					return nil
				},
			}, nil
		},
	}
	a.setUpdaterBackend(backend)
	u := a.updater()

	// Default autoDownload is true and exposed in About window.
	if !u.AutoDownload() {
		t.Fatal("updates.autoDownload should default to true")
	}
	tt := ui.NewTester(a.aboutView, 480, 450)
	tt.Frame()
	if !tt.HasText("自动下载更新") {
		t.Fatalf("aboutView missing 自动下载更新; texts=%v", tt.Texts())
	}

	// Toggle off -> persisted and prevents auto-download.
	if err := tt.Click("自动下载更新"); err != nil {
		t.Fatalf("click auto-download off: %v", err)
	}
	if u.AutoDownload() || a.st.Pref(prefUpdatesAutoDownload, "") != "false" {
		t.Fatalf("expected updates.autoDownload=false, got %v / %q", u.AutoDownload(), a.st.Pref(prefUpdatesAutoDownload, ""))
	}

	u.StartAutoCheck(5*time.Millisecond, 20*time.Millisecond)
	defer u.StopAutoCheck()

	waitUntil(t, 2*time.Second, func() bool {
		snap := u.snapshot()
		return snap.Status == updateAvailable && snap.AvailableVersion == "0.1.3"
	})
	time.Sleep(50 * time.Millisecond)
	if installHits.Load() != 0 {
		t.Fatalf("expected 0 auto-downloads while autoDownload=false, got %d", installHits.Load())
	}

	// Toggle back on -> next poll downloads in background and reaches readyToRelaunch.
	tt.Frame()
	if err := tt.Click("自动下载更新"); err != nil {
		t.Fatalf("click auto-download on: %v", err)
	}
	if !u.AutoDownload() || a.st.Pref(prefUpdatesAutoDownload, "") != "true" {
		t.Fatalf("expected updates.autoDownload=true, got %v / %q", u.AutoDownload(), a.st.Pref(prefUpdatesAutoDownload, ""))
	}

	waitUntil(t, 2*time.Second, func() bool {
		snap := u.snapshot()
		return snap.Status == updateDownloading && snap.Progress == 40 && snap.PillVisible
	})
	close(installGate)

	waitUntil(t, 2*time.Second, func() bool {
		snap := u.snapshot()
		return snap.Status == updateReadyToRelaunch && snap.Progress == 100 && snap.PillVisible
	})
	if installHits.Load() != 1 {
		t.Fatalf("expected exactly 1 auto-download, got %d", installHits.Load())
	}
	if backend.relaunchHits.Load() != 0 {
		t.Fatal("auto-download must never auto-relaunch")
	}
}
