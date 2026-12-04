package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func TestWP6SyncSettingsCardsAndSwitchLabelToggle(t *testing.T) {
	a := newWebDAVSyncTestApp(t, nil)
	const nutstoreURL = "https://dav.jianguoyun.com/dav/Gotero/"
	_ = a.st.SetPref(prefWebDAVURL, nutstoreURL)
	_ = a.st.SetPref(prefWebDAVUsername, "researcher@example.com")
	a.webdavMarkFirstSyncDone(nutstoreURL)
	a.set.pane = paneSync

	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{
		"同步",
		"用坚果云、Nextcloud 这类 WebDAV 网盘，在几台电脑之间同步整个文库。",
		"自动同步",
		"网盘",
		"坚果云",
		"在这台电脑上同步",
		"恢复与强制覆盖",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in texts: %v", want, tt.Texts())
		}
	}

	if a.webdavEnabled() {
		t.Fatal("expected webdavEnabled initially false")
	}
	if err := tt.Click("在这台电脑上同步"); err != nil {
		t.Fatalf("click switch row label 在这台电脑上同步: %v", err)
	}
	tt.Frame()
	if !a.webdavEnabled() {
		t.Fatal("expected webdavEnabled = true after clicking label")
	}
	if got := a.st.Pref(prefWebDAVEnabled, ""); got != "true" {
		t.Fatalf("pref %s = %q, want \"true\"", prefWebDAVEnabled, got)
	}

	if !a.webdavAutoEnabled() {
		t.Fatal("expected webdavAutoEnabled default true")
	}
	if err := tt.Click("自动同步"); err != nil {
		t.Fatalf("click switch row label 自动同步: %v", err)
	}
	tt.Frame()
	if a.webdavAutoEnabled() {
		t.Fatal("expected webdavAutoEnabled = false after clicking label")
	}
	if got := a.st.Pref(prefWebDAVAuto, ""); got != "false" {
		t.Fatalf("pref %s = %q, want \"false\"", prefWebDAVAuto, got)
	}

	if err := tt.Click("在这台电脑上同步"); err != nil {
		t.Fatalf("click switch row label again: %v", err)
	}
	tt.Frame()
	if a.webdavEnabled() {
		t.Fatal("expected webdavEnabled = false after second label click")
	}
	if got := a.st.Pref(prefWebDAVEnabled, ""); got != "false" {
		t.Fatalf("pref %s = %q, want \"false\"", prefWebDAVEnabled, got)
	}
}

func TestWP6SyncServerSummaryCollapseEditAndStatusCard(t *testing.T) {
	a := newWebDAVSyncTestApp(t, nil)
	const nutstoreURL = "https://dav.jianguoyun.com/dav/Gotero/"
	_ = a.st.SetPref(prefWebDAVEnabled, "true")
	_ = a.st.SetPref(prefWebDAVURL, nutstoreURL)
	_ = a.st.SetPref(prefWebDAVUsername, "researcher@example.com")
	_ = a.st.SetPref(prefWebDAVPassword, "app-secret")
	a.webdavMarkFirstSyncDone(nutstoreURL)
	_ = a.st.SetPref(prefWebDAVLastSyncAt, "2026-12-04 09:20")
	_ = a.st.SetPref(prefWebDAVLastSummary, "上传 18 · 下载 6 · 跳过 142 · 附件 12 个")

	a.set.pane = paneSync
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{"已同步", "坚果云", "researcher@example.com", "修改…"} {
		if !tt.HasText(want) {
			t.Fatalf("collapsed view missing %q: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("修改…"); err != nil {
		t.Fatalf("click 修改…: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"网盘地址", "用户名", "应用密码", "验证连接", "完成"} {
		if !tt.HasText(want) {
			t.Fatalf("expanded edit view missing %q: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("完成"); err != nil {
		t.Fatalf("click 完成: %v", err)
	}
	tt.Frame()
	if !tt.HasText("坚果云") || !tt.HasText("修改…") {
		t.Fatalf("expected collapsed server summary after 完成: %v", tt.Texts())
	}

	// Verify danger connection status renders in top status card.
	a.webdavSync.mu.Lock()
	a.webdavSync.verifyKind = webdavMsgErr
	a.webdavSync.verifyMsg = "连接失败：认证失败（HTTP 401）"
	a.webdavSync.mu.Unlock()
	tt.Frame()
	if !tt.HasText("连接失败") || !tt.HasText("连接失败：认证失败（HTTP 401）") {
		t.Fatalf("expected connection error in top status card: %v", tt.Texts())
	}

	// Verify success connection status renders in top status card before first sync.
	_ = a.st.SetPref(prefWebDAVLastSyncAt, "")
	a.webdavSync.mu.Lock()
	a.webdavSync.verifyKind = webdavMsgOK
	a.webdavSync.verifyMsg = "连接成功，网盘可正常读写"
	a.webdavSync.mu.Unlock()
	tt.Frame()
	if !tt.HasText("连接成功") || !tt.HasText("连接成功，网盘可正常读写") {
		t.Fatalf("expected connection ok in top status card: %v", tt.Texts())
	}
}

func TestWP6SyncScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_WP6_SHOTS") != "1" {
		t.Skip("set GOTERO_WP6_SHOTS=1 to write WP-6 screenshots")
	}
	outDir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	render := func(dark bool, name string) {
		t.Helper()
		a := newWebDAVSyncTestApp(t, nil)
		const nutstoreURL = "https://dav.jianguoyun.com/dav/Gotero/"
		_ = a.st.SetPref(prefWebDAVEnabled, "true")
		_ = a.st.SetPref(prefWebDAVURL, nutstoreURL)
		_ = a.st.SetPref(prefWebDAVUsername, "researcher@example.com")
		_ = a.st.SetPref(prefWebDAVPassword, "app-secret")
		a.webdavMarkFirstSyncDone(nutstoreURL)
		_ = a.st.SetPref(prefWebDAVLastSyncAt, "今天 13:20")
		_ = a.st.SetPref(prefWebDAVLastSummary, "上传 18 项，下载 6 项")

		putSyncItem(t, a.st, "ATTN001", "Attention Is All You Need")
		if _, err := a.st.SaveConflict(store.WebDAVConflict{
			EntityType:  sync.OpEntityItem,
			EntityKey:   "ATTN001",
			Field:       "tags",
			Winner:      "local",
			LocalValue:  `"#模型/Transformer, /精读, 方法/基线"`,
			RemoteValue: `"#模型/Transformer, /精读"`,
		}); err != nil {
			t.Fatal(err)
		}

		a.set.pane = paneSync
		tt := ui.NewTester(a.settingsView, 760, 560)
		tt.SetScale(2)
		tt.SetDark(dark)
		tt.Frame()

		img := tt.Image()
		if img == nil {
			t.Fatalf("nil image for %s", name)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(outDir, name), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	render(false, "wp6-sync-light.png")
	render(true, "wp6-sync-dark.png")
}
