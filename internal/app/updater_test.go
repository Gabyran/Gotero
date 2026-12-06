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

type mockUpdateBackend struct {
	mu           sync.Mutex
	enabled      bool
	prereleases  bool
	source       mygo.UpdateSource
	checkFn      func(ctx context.Context, prereleases bool) (*updateCandidate, error)
	relaunchHits atomic.Int32
}

func (m *mockUpdateBackend) Enabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enabled
}

func (m *mockUpdateBackend) Prereleases() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.prereleases
}

func (m *mockUpdateBackend) SetPrereleases(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prereleases = on
}

func (m *mockUpdateBackend) SetSource(s mygo.UpdateSource) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.source = s
}

func (m *mockUpdateBackend) Check(ctx context.Context) (*updateCandidate, error) {
	m.mu.Lock()
	fn := m.checkFn
	pre := m.prereleases
	m.mu.Unlock()
	if fn == nil {
		return nil, nil
	}
	return fn(ctx, pre)
}

func (m *mockUpdateBackend) Relaunch() {
	m.relaunchHits.Add(1)
}

type mockUpdateSource struct{}

func (mockUpdateSource) Manifest(context.Context, bool) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("{}")), nil
}

func (mockUpdateSource) Open(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("")), nil
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func TestUpdaterStatesAndCallbacks(t *testing.T) {
	fixedNow := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	t.Run("unconfigured when disabled or ErrUpdatesDisabled", func(t *testing.T) {
		a := testApp(t)
		backend := &mockUpdateBackend{enabled: false}
		a.setUpdaterBackend(backend)
		u := a.updater()

		if got := u.snapshot().Status; got != updateUnconfigured {
			t.Fatalf("initial status = %q, want %q", got, updateUnconfigured)
		}
		err := u.Check(context.Background())
		if !errors.Is(err, mygo.ErrUpdatesDisabled) {
			t.Fatalf("Check err = %v, want ErrUpdatesDisabled", err)
		}
		if got := u.snapshot().Status; got != updateUnconfigured {
			t.Fatalf("status after disabled check = %q, want %q", got, updateUnconfigured)
		}

		// Enabled returns true but Check returns ErrUpdatesDisabled.
		backend2 := &mockUpdateBackend{
			enabled: true,
			checkFn: func(context.Context, bool) (*updateCandidate, error) {
				return nil, mygo.ErrUpdatesDisabled
			},
		}
		a.setUpdaterBackend(backend2)
		_ = u.Check(context.Background())
		if got := u.snapshot().Status; got != updateUnconfigured {
			t.Fatalf("status after ErrUpdatesDisabled = %q, want %q", got, updateUnconfigured)
		}
	})

	t.Run("up to date updates lastCheckedAt", func(t *testing.T) {
		a := testApp(t)
		backend := &mockUpdateBackend{
			enabled: true,
			checkFn: func(context.Context, bool) (*updateCandidate, error) {
				return nil, nil
			},
		}
		u := newUpdaterManager(a.st, backend, nil, func() time.Time { return fixedNow })
		if err := u.Check(context.Background()); err != nil {
			t.Fatalf("Check failed: %v", err)
		}
		snap := u.snapshot()
		if snap.Status != updateUpToDate {
			t.Fatalf("status = %q, want %q", snap.Status, updateUpToDate)
		}
		wantTS := fixedNow.Format(time.RFC3339)
		if snap.LastCheckedAt != wantTS {
			t.Fatalf("lastCheckedAt = %q, want %q", snap.LastCheckedAt, wantTS)
		}
		if got := a.st.Pref(prefUpdatesLastCheckedAt, ""); got != wantTS {
			t.Fatalf("persisted lastCheckedAt = %q, want %q", got, wantTS)
		}
	})

	t.Run("network error transitions to error without relaunch", func(t *testing.T) {
		a := testApp(t)
		backend := &mockUpdateBackend{
			enabled: true,
			checkFn: func(context.Context, bool) (*updateCandidate, error) {
				return nil, errors.New("mygo: checking for updates: dial tcp: connection refused")
			},
		}
		u := newUpdaterManager(a.st, backend, nil, func() time.Time { return fixedNow })
		if err := u.Check(context.Background()); err == nil {
			t.Fatal("expected error")
		}
		snap := u.snapshot()
		if snap.Status != updateError {
			t.Fatalf("status = %q, want %q", snap.Status, updateError)
		}
		if !strings.Contains(snap.ErrorMessage, "connection refused") {
			t.Fatalf("unexpected error message: %q", snap.ErrorMessage)
		}
		if u.Relaunch() {
			t.Fatal("Relaunch must not trigger when update is not ready")
		}
		if backend.relaunchHits.Load() != 0 {
			t.Fatalf("relaunch hits = %d, want 0", backend.relaunchHits.Load())
		}
	})

	t.Run("available -> download progress -> readyToRelaunch -> relaunch", func(t *testing.T) {
		a := testApp(t)
		var progressSeen []int
		var mu sync.Mutex

		backend := &mockUpdateBackend{
			enabled: true,
			checkFn: func(context.Context, bool) (*updateCandidate, error) {
				return &updateCandidate{
					Version: "0.1.1",
					Notes:   "修复若干已知问题",
					Install: func(_ context.Context, progress func(downloaded, total int64)) error {
						progress(25, 100)
						progress(45, 100)
						progress(100, 100)
						return nil
					},
				}, nil
			},
		}
		var u *updaterManager
		u = newUpdaterManager(a.st, backend, func() {
			snap := u.snapshot()
			if snap.Status == updateDownloading {
				mu.Lock()
				progressSeen = append(progressSeen, snap.Progress)
				mu.Unlock()
			}
		}, func() time.Time { return fixedNow })

		if err := u.Check(context.Background()); err != nil {
			t.Fatalf("Check failed: %v", err)
		}
		snap := u.snapshot()
		if snap.Status != updateAvailable || snap.AvailableVersion != "0.1.1" {
			t.Fatalf("unexpected snapshot after check: %+v", snap)
		}

		if err := u.Install(context.Background()); err != nil {
			t.Fatalf("Install failed: %v", err)
		}
		snap = u.snapshot()
		if snap.Status != updateReadyToRelaunch || snap.Progress != 100 {
			t.Fatalf("unexpected snapshot after install: %+v", snap)
		}
		// Never auto-relaunches silently after Install.
		if backend.relaunchHits.Load() != 0 {
			t.Fatalf("Install should not auto-relaunch, got %d", backend.relaunchHits.Load())
		}
		mu.Lock()
		gotProgress := append([]int(nil), progressSeen...)
		mu.Unlock()
		if len(gotProgress) < 3 {
			t.Fatalf("expected progress notifications, got %v", gotProgress)
		}

		if !u.Relaunch() {
			t.Fatal("expected Relaunch() to succeed in readyToRelaunch state")
		}
		if backend.relaunchHits.Load() != 1 {
			t.Fatalf("relaunch hits = %d, want 1", backend.relaunchHits.Load())
		}
	})

	t.Run("SetSource delegates to backend", func(t *testing.T) {
		a := testApp(t)
		backend := &mockUpdateBackend{enabled: true}
		a.setUpdaterBackend(backend)
		src := mockUpdateSource{}
		a.updater().SetSource(src)
		if backend.source == nil {
			t.Fatal("expected SetSource to forward to backend")
		}
	})

	t.Run("default mygoUpdateBackend reports disabled in test build", func(t *testing.T) {
		b := mygoUpdateBackend{}
		if b.Enabled() {
			t.Fatal("expected mygo.Updater.Enabled() == false in test binary without packageUpdateKey")
		}
		if _, err := b.Check(context.Background()); !errors.Is(err, mygo.ErrUpdatesDisabled) {
			t.Fatalf("expected ErrUpdatesDisabled, got %v", err)
		}
	})
}

func TestUpdaterPreferencesAndMaybeAutoCheck(t *testing.T) {
	a := testApp(t)
	backend1 := &mockUpdateBackend{enabled: true}
	a.setUpdaterBackend(backend1)
	u1 := a.updater()

	if !u1.AutoCheck() {
		t.Fatal("updates.autoCheck should default to true")
	}
	if u1.Prereleases() {
		t.Fatal("updates.prereleases should default to false")
	}

	if err := u1.SetAutoCheck(false); err != nil {
		t.Fatal(err)
	}
	if err := u1.SetPrereleases(true); err != nil {
		t.Fatal(err)
	}
	if got := a.st.Pref(prefUpdatesAutoCheck, ""); got != "false" {
		t.Fatalf("updates.autoCheck = %q, want false", got)
	}
	if got := a.st.Pref(prefUpdatesPrereleases, ""); got != "true" {
		t.Fatalf("updates.prereleases = %q, want true", got)
	}
	if !backend1.Prereleases() {
		t.Fatal("expected backend.SetPrereleases(true) to be called")
	}
	if u1.MaybeAutoCheck() {
		t.Fatal("MaybeAutoCheck must return false when updates.autoCheck is false")
	}

	// Simulate fresh manager reading persisted prefs from the same store.
	var checkedWithPre atomic.Bool
	checkDone := make(chan struct{}, 1)
	backend2 := &mockUpdateBackend{
		enabled: true,
		checkFn: func(_ context.Context, pre bool) (*updateCandidate, error) {
			checkedWithPre.Store(pre)
			select {
			case checkDone <- struct{}{}:
			default:
			}
			return nil, nil
		},
	}
	u2 := newUpdaterManager(a.st, backend2, nil, time.Now)
	if u2.AutoCheck() {
		t.Fatal("expected persisted autoCheck=false on reload")
	}
	if !u2.Prereleases() || !backend2.Prereleases() {
		t.Fatal("expected persisted prereleases=true to sync to backend on reload")
	}
	if err := u2.SetAutoCheck(true); err != nil {
		t.Fatal(err)
	}
	if !u2.MaybeAutoCheck() {
		t.Fatal("expected MaybeAutoCheck to start when autoCheck=true and enabled=true")
	}
	select {
	case <-checkDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for MaybeAutoCheck")
	}
	waitUntil(t, 2*time.Second, func() bool {
		return u2.snapshot().Status == updateUpToDate
	})
	if !checkedWithPre.Load() {
		t.Fatal("expected check to run with prereleases=true")
	}
	if backend2.relaunchHits.Load() != 0 {
		t.Fatal("auto check must never trigger relaunch")
	}
}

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

func TestUpdaterAutoCheckLoopAndErrorPreservation(t *testing.T) {
	a := testApp(t)
	var hits atomic.Int32
	backend := &mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			switch hits.Add(1) {
			case 1:
				return nil, nil
			case 2:
				return &updateCandidate{Version: "0.1.2", Notes: "新版本"}, nil
			case 3:
				return nil, errors.New("network unreachable")
			default:
				return &updateCandidate{Version: "0.1.3", Notes: "更新的版本"}, nil
			}
		},
	}
	a.setUpdaterBackend(backend)
	u := a.updater()

	// Idempotent start.
	u.StartAutoCheck(10*time.Millisecond, 25*time.Millisecond)
	u.StartAutoCheck(10*time.Millisecond, 25*time.Millisecond)
	defer u.StopAutoCheck()

	// Poll 2 discovers 0.1.2 -> pill becomes visible.
	waitUntil(t, 2*time.Second, func() bool {
		snap := u.snapshot()
		return snap.Status == updateAvailable && snap.AvailableVersion == "0.1.2" && snap.PillVisible
	})

	// Skip 0.1.2, then poll 3 hits a transient network error (must not clobber available state)
	// and poll 4 discovers 0.1.3 which supersedes skipped 0.1.2 and shows the pill again.
	if err := u.SkipAvailableVersion(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		snap := u.snapshot()
		return snap.Status == updateAvailable && snap.AvailableVersion == "0.1.3" && snap.PillVisible
	})
	if backend.relaunchHits.Load() != 0 {
		t.Fatal("auto poll must never trigger relaunch")
	}

	// Stopping twice is safe.
	u.StopAutoCheck()
	u.StopAutoCheck()
}

func TestUpdaterAutoCheckLoopRespectsToggleAndCancelsOnStop(t *testing.T) {
	a := testApp(t)
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	var hits atomic.Int32

	backend := &mockUpdateBackend{
		enabled: true,
		checkFn: func(ctx context.Context, _ bool) (*updateCandidate, error) {
			hits.Add(1)
			select {
			case started <- struct{}{}:
			default:
			}
			<-ctx.Done()
			select {
			case canceled <- struct{}{}:
			default:
			}
			return nil, ctx.Err()
		},
	}
	a.setUpdaterBackend(backend)
	u := a.updater()

	// When autoCheck is disabled, polling should not invoke backend.Check.
	if err := u.SetAutoCheck(false); err != nil {
		t.Fatal(err)
	}
	u.StartAutoCheck(5*time.Millisecond, 15*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	if hits.Load() != 0 {
		u.StopAutoCheck()
		t.Fatalf("expected 0 backend checks when autoCheck=false, got %d", hits.Load())
	}

	// Enabling autoCheck allows subsequent tick to run; StopAutoCheck cancels in-flight check promptly.
	if err := u.SetAutoCheck(true); err != nil {
		u.StopAutoCheck()
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		u.StopAutoCheck()
		t.Fatal("timed out waiting for auto poll after enabling autoCheck")
	}

	done := make(chan struct{})
	go func() {
		u.StopAutoCheck()
		close(done)
	}()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("expected StopAutoCheck to cancel in-flight check context")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("StopAutoCheck did not return promptly")
	}
}

func TestUpdaterAutoCheckWallClockWake(t *testing.T) {
	a := testApp(t)
	var clockMu sync.Mutex
	cur := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return cur
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		cur = cur.Add(d)
		clockMu.Unlock()
	}

	var hits atomic.Int32
	backend := &mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			if hits.Add(1) == 1 {
				return nil, nil
			}
			return &updateCandidate{Version: "0.1.2"}, nil
		},
	}
	u := newUpdaterManager(a.st, backend, nil, nowFn)
	u.startAutoCheckLoop(0, 2*time.Hour, 15*time.Millisecond)
	defer u.StopAutoCheck()

	waitUntil(t, 2*time.Second, func() bool {
		return hits.Load() == 1 && u.snapshot().Status == updateUpToDate
	})
	// Before 2h wall clock elapses, heartbeat ticks must not trigger another check.
	time.Sleep(45 * time.Millisecond)
	if hits.Load() != 1 {
		t.Fatalf("expected 1 check before interval elapsed, got %d", hits.Load())
	}

	// Simulate waking after 2h sleep: next heartbeat triggers check immediately.
	advance(2*time.Hour + time.Minute)
	waitUntil(t, 2*time.Second, func() bool {
		return hits.Load() >= 2 && u.snapshot().Status == updateAvailable && u.snapshot().AvailableVersion == "0.1.2"
	})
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

func TestUpdaterAutoDownloadRespectsSkipAndFallbackOnError(t *testing.T) {
	a := testApp(t)
	var failFirst atomic.Bool
	failFirst.Store(true)
	var version atomic.Value
	version.Store("0.1.2")
	var installHits atomic.Int32

	backend := &mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			v := version.Load().(string)
			return &updateCandidate{
				Version: v,
				Install: func(context.Context, func(int64, int64)) error {
					installHits.Add(1)
					if v == "0.1.2" && failFirst.Load() {
						return errors.New("read-only volume")
					}
					return nil
				},
			}, nil
		},
	}
	a.setUpdaterBackend(backend)
	u := a.updater()

	// Pre-skip 0.1.2: auto-poll must NOT auto-download it.
	if err := a.st.SetPref(prefUpdatesSkippedVersion, "0.1.2"); err != nil {
		t.Fatal(err)
	}
	u.loadPrefsLocked(a.st)
	u.StartAutoCheck(5*time.Millisecond, 20*time.Millisecond)
	defer u.StopAutoCheck()

	waitUntil(t, 2*time.Second, func() bool {
		return u.snapshot().Status == updateAvailable && u.snapshot().AvailableVersion == "0.1.2"
	})
	time.Sleep(50 * time.Millisecond)
	if installHits.Load() != 0 {
		t.Fatalf("skipped version must not auto-download, got %d hits", installHits.Load())
	}

	// Clear skip: auto-download attempts once, fails silently back to updateAvailable (not updateError),
	// and does not endlessly retry 0.1.2 on later ticks.
	u.mu.Lock()
	u.skippedVersion = ""
	u.mu.Unlock()
	waitUntil(t, 2*time.Second, func() bool {
		return installHits.Load() == 1 && u.snapshot().Status == updateAvailable
	})
	time.Sleep(60 * time.Millisecond)
	if installHits.Load() != 1 {
		t.Fatalf("failed auto-download should not retry same version repeatedly, got %d hits", installHits.Load())
	}
	if snap := u.snapshot(); snap.Status != updateAvailable || snap.ErrorMessage != "" {
		t.Fatalf("failed auto-download should fall back silently to available, got status=%s err=%q", snap.Status, snap.ErrorMessage)
	}

	// A newer version 0.1.3 arrives -> auto-downloads and reaches readyToRelaunch.
	version.Store("0.1.3")
	waitUntil(t, 2*time.Second, func() bool {
		snap := u.snapshot()
		return snap.Status == updateReadyToRelaunch && snap.AvailableVersion == "0.1.3"
	})
}

func TestUpdaterStopCancelsInFlightAutoDownload(t *testing.T) {
	a := testApp(t)
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)

	backend := &mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.1.4",
				Install: func(ctx context.Context, _ func(int64, int64)) error {
					select {
					case started <- struct{}{}:
					default:
					}
					<-ctx.Done()
					select {
					case canceled <- struct{}{}:
					default:
					}
					return ctx.Err()
				},
			}, nil
		},
	}
	a.setUpdaterBackend(backend)
	u := a.updater()
	u.StartAutoCheck(5*time.Millisecond, time.Hour)

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		u.StopAutoCheck()
		t.Fatal("timed out waiting for auto-download to start")
	}

	done := make(chan struct{})
	go func() {
		u.StopAutoCheck()
		close(done)
	}()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("expected StopAutoCheck to cancel in-flight auto-download")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("StopAutoCheck did not return promptly after canceling download")
	}
}


