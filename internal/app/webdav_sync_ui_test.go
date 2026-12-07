//go:build mygo_v0_pending

package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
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
		"用坚果云、InfiniCLOUD、Nextcloud 等 WebDAV 网盘，或 R2、S3、MinIO 等对象存储，在几台电脑之间同步整个文库。",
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

func TestWebDAVProviderSelectionPresetsAndAutoDetect(t *testing.T) {
	a := newWebDAVSyncTestApp(t, nil)
	a.set.pane = paneSync

	tt := ui.NewTester(a.settingsView, 760, 820)
	tt.Frame()

	if !tt.HasText("网盘服务") {
		t.Fatalf("missing provider selector label 网盘服务: %v", tt.Texts())
	}

	// Switch to InfiniCLOUD via dropdown.
	if err := clickPopUp(tt, "网盘服务"); err != nil {
		t.Fatalf("open provider dropdown: %v", err)
	}
	if err := tt.Click("InfiniCLOUD"); err != nil {
		t.Fatalf("pick InfiniCLOUD: %v", err)
	}
	tt.Frame()

	if got := a.st.Pref(prefWebDAVProvider, ""); got != string(sync.WebDAVProviderInfiniCloud) {
		t.Fatalf("pref %s = %q, want %q", prefWebDAVProvider, got, sync.WebDAVProviderInfiniCloud)
	}
	if !tt.HasText("在 InfiniCLOUD「My Page → Apps Connection」生成的 Apps Password，只存在这台电脑上") {
		t.Fatalf("missing InfiniCLOUD password hint: %v", tt.Texts())
	}

	// Switch to Koofr -> auto-fills default Koofr WebDAV URL.
	if err := clickPopUp(tt, "网盘服务"); err != nil {
		t.Fatalf("open provider dropdown for Koofr: %v", err)
	}
	if err := tt.Click("Koofr"); err != nil {
		t.Fatalf("pick Koofr: %v", err)
	}
	tt.Frame()

	if got := a.st.Pref(prefWebDAVURL, ""); got != "https://app.koofr.net/dav/Koofr/Gotero/" {
		t.Fatalf("Koofr default URL = %q, want https://app.koofr.net/dav/Koofr/Gotero/", got)
	}
	if !tt.HasText("在 Koofr「Preferences → Password → App passwords」生成应用密码，只存在这台电脑上") {
		t.Fatalf("missing Koofr password hint: %v", tt.Texts())
	}

	// Switch back to InfiniCLOUD -> clears previous Koofr default preset URL.
	if err := clickPopUp(tt, "网盘服务"); err != nil {
		t.Fatalf("open provider dropdown back to InfiniCLOUD: %v", err)
	}
	if err := tt.Click("InfiniCLOUD"); err != nil {
		t.Fatalf("pick InfiniCLOUD again: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref(prefWebDAVURL, ""); got != "" {
		t.Fatalf("expected Koofr preset URL cleared when switching to InfiniCLOUD, got %q", got)
	}

	// Switch to Custom, then type an InfiniCLOUD URL directly -> provider auto-detects InfiniCLOUD.
	if err := clickPopUp(tt, "网盘服务"); err != nil {
		t.Fatalf("open provider dropdown for custom: %v", err)
	}
	if err := tt.Click("自定义 WebDAV"); err != nil {
		t.Fatalf("pick 自定义 WebDAV: %v", err)
	}
	tt.Frame()

	if err := tt.Click("输入网盘地址"); err != nil {
		t.Fatalf("click URL input: %v", err)
	}
	tt.Type("https://momo.teracloud.jp/dav/Gotero/")
	tt.Frame()

	if got := a.st.Pref(prefWebDAVProvider, ""); got != string(sync.WebDAVProviderInfiniCloud) {
		t.Fatalf("expected auto-detected provider %q, got %q", sync.WebDAVProviderInfiniCloud, got)
	}

	// Verify collapsed summary renders recognized names for mainstream providers.
	providerCases := []struct {
		url  string
		id   sync.WebDAVProviderID
		want string
	}{
		{"https://momo.teracloud.jp/dav/Gotero/", sync.WebDAVProviderInfiniCloud, "InfiniCLOUD"},
		{"https://app.koofr.net/dav/Koofr/Gotero/", sync.WebDAVProviderKoofr, "Koofr"},
		{"https://mynas.synology.me:5006/Gotero/", sync.WebDAVProviderSynology, "群晖 NAS"},
		{"https://alist.example.com/dav/Gotero/", sync.WebDAVProviderAList, "AList / OpenList"},
		{"https://webdav.yandex.com/Gotero/", sync.WebDAVProviderYandex, "Yandex Disk"},
		{"https://ewebdav.pcloud.com/Gotero/", sync.WebDAVProviderPCloud, "pCloud"},
		{"https://dav.box.com/dav/Gotero/", sync.WebDAVProviderBox, "Box"},
		{"https://cloud.example.com/remote.php/dav/files/alice/Gotero/", sync.WebDAVProviderNextcloud, "Nextcloud"},
		{"https://files.example.com/owncloud/remote.php/dav/files/alice/", sync.WebDAVProviderOwnCloud, "ownCloud"},
	}
	for _, tc := range providerCases {
		if got := webdavProviderName(tc.url, tc.id); got != tc.want {
			t.Errorf("webdavProviderName(%q, %q) = %q, want %q", tc.url, tc.id, got, tc.want)
		}
	}
}

func TestWebDAVInfiniCloudValidationAndErrorMessages(t *testing.T) {
	a := newWebDAVSyncTestApp(t, nil)
	a.set.pane = paneSync

	tt := ui.NewTester(a.settingsView, 760, 820)
	tt.Frame()

	// Pasting InfiniCLOUD web portal URL shows specific actionable guidance.
	if err := tt.Click("输入网盘地址"); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://my.infini-cloud.net/")
	tt.Frame()
	if err := tt.Click("验证连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("这是 InfiniCLOUD 网页入口，请在 My Page → Apps Connection 复制专属 WebDAV 地址（形如 https://节点.teracloud.jp/dav/）") {
		t.Fatalf("expected InfiniCLOUD portal error, got: %v", tt.Texts())
	}

	// Placeholder URL shows placeholder replacement guidance.
	if err := tt.Click("输入网盘地址"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://<节点>.teracloud.jp/dav/Gotero/")
	tt.Frame()
	if err := tt.Click("验证连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("请将网盘地址中的占位符替换为你的实际节点或用户名") {
		t.Fatalf("expected placeholder error, got: %v", tt.Texts())
	}

	// Check new HTTP status & stall error formatting.
	for status, wantSub := range map[int]string{
		403: "访问被拒绝",
		405: "WebDAV 专用地址",
		409: "父级目录不存在",
		507: "存储空间不足",
	} {
		got := a.webdavFormatError(&sync.APIError{Status: status})
		if got == "" || !bytes.Contains([]byte(got), []byte(wantSub)) {
			t.Errorf("webdavFormatError(HTTP %d) = %q, want substring %q", status, got, wantSub)
		}
	}
	if got := a.webdavFormatError(&sync.APIError{Status: 403, Method: "MKCOL"}); !bytes.Contains([]byte(got), []byte("手动建好目录")) {
		t.Errorf("webdavFormatError(MKCOL 403) = %q, want folder creation guidance", got)
	}
	if got := a.webdavFormatError(sync.ErrWebDAVStalled); !bytes.Contains([]byte(got), []byte("长时间无响应")) {
		t.Errorf("webdavFormatError(ErrWebDAVStalled) = %q, want stall hint", got)
	}
}

func TestWebDAVProviderSelectEnglishLocale(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	// Verify every Chinese label/hint in sync.WebDAVProviders() is translated in en-US.
	cat := i18n.CatalogFor(i18n.EnUS)
	hasHan := func(s string) bool {
		for _, r := range s {
			if r >= 0x4E00 && r <= 0x9FFF {
				return true
			}
		}
		return false
	}
	for _, p := range sync.WebDAVProviders() {
		for _, field := range []string{p.Name, p.URLPlaceholder, p.URLHint, p.UsernamePlaceholder, p.PasswordHint} {
			if field != "" && hasHan(field) && !cat.Has(field) {
				t.Errorf("provider %q missing en-US catalog translation for %q", p.ID, field)
			}
		}
	}
	for _, p := range sync.S3Providers() {
		for _, field := range []string{p.Name, p.EndpointPlaceholder, p.EndpointHint, p.SecretHint} {
			if field != "" && hasHan(field) && !cat.Has(field) {
				t.Errorf("s3 provider %q missing en-US catalog translation for %q", p.ID, field)
			}
		}
	}

	a := newWebDAVSyncTestApp(t, nil)
	_ = a.st.SetPref(prefWebDAVProvider, string(sync.WebDAVProviderInfiniCloud))
	a.set.pane = paneSync

	tt := ui.NewTester(a.settingsView, 640, 820)
	tt.Frame()

	for _, want := range []string{
		"Provider",
		"InfiniCLOUD",
		"WebDAV URL",
		"Apps Password generated under InfiniCLOUD My Page → Apps Connection. It stays on this computer.",
	} {
		if !tt.HasText(want) {
			t.Fatalf("en-US sync pane missing %q; texts=%v", want, tt.Texts())
		}
	}
}

func TestS3BackendSwitchPresetsAndSecretRedaction(t *testing.T) {
	a := newWebDAVSyncTestApp(t, nil)
	// Pre-populate WebDAV URL so we also verify switching to S3 preserves WebDAV prefs.
	_ = a.st.SetPref(prefWebDAVURL, "https://momo.teracloud.jp/dav/Gotero/")
	a.set.pane = paneSync

	tt := ui.NewTester(a.settingsView, 760, 1100)
	tt.Frame()

	// Switch backend from WebDAV to S3 Object Storage.
	if err := clickPopUp(tt, "同步方式"); err != nil {
		t.Fatalf("open backend selector: %v", err)
	}
	if err := tt.Click("S3 对象存储"); err != nil {
		t.Fatalf("pick S3 对象存储: %v", err)
	}
	tt.Frame()

	if got := a.st.Pref(prefSyncBackend, ""); got != syncBackendS3 {
		t.Fatalf("pref %s = %q, want %q", prefSyncBackend, got, syncBackendS3)
	}
	for _, want := range []string{
		"Cloudflare R2",
		"Endpoint 地址",
		"存储桶（Bucket）",
		"目录前缀（可选）",
		"区域（Region）",
		"Access Key ID",
		"Secret Access Key",
		"路径风格（Path-Style）",
	} {
		if !tt.HasText(want) {
			t.Fatalf("S3 form missing %q: %v", want, tt.Texts())
		}
	}

	// Switch S3 preset to MinIO / 自建 S3 -> PathStyle defaults true, Region us-east-1.
	if err := clickPopUp(tt, "S3 服务"); err != nil {
		t.Fatalf("open S3 provider dropdown: %v", err)
	}
	if err := tt.Click("MinIO / 自建 S3"); err != nil {
		t.Fatalf("pick MinIO: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref(prefS3Provider, ""); got != string(sync.S3ProviderMinIO) {
		t.Fatalf("pref %s = %q, want %q", prefS3Provider, got, sync.S3ProviderMinIO)
	}
	if !a.st.PrefBool(prefS3PathStyle, false) {
		t.Fatal("expected MinIO preset to enable PathStyle by default")
	}

	// Verify Secret Access Key is redacted from errors and logs.
	const secret = "s3-super-secret-key-9988!"
	_ = a.st.SetPref(prefS3AccessKeyID, "AKIAEXAMPLE")
	_ = a.st.SetPref(prefS3SecretAccessKey, secret)
	if redacted := a.webdavRedact("signature failed for " + secret); bytes.Contains([]byte(redacted), []byte(secret)) {
		t.Fatalf("S3 secret leaked in webdavRedact: %q", redacted)
	}

	// Verify S3Error formatting.
	for code, wantSub := range map[string]string{
		"NoSuchBucket":          "存储桶（Bucket）不存在",
		"SignatureDoesNotMatch": "Access Key ID 与 Secret Access Key",
		"AccessDenied":          "读写与列举权限",
		"RequestTimeTooSkewed":  "系统时钟",
		"PermanentRedirect":     "不匹配",
	} {
		got := a.webdavFormatError(&sync.S3Error{Status: 403, Code: code})
		if !bytes.Contains([]byte(got), []byte(wantSub)) {
			t.Errorf("webdavFormatError(S3 %s) = %q, want substring %q", code, got, wantSub)
		}
	}

	// Switching back to WebDAV restores previously saved WebDAV URL untouched.
	if err := clickPopUp(tt, "同步方式"); err != nil {
		t.Fatalf("reopen backend selector: %v", err)
	}
	if err := tt.Click("WebDAV"); err != nil {
		t.Fatalf("switch back to WebDAV: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref(prefWebDAVURL, ""); got != "https://momo.teracloud.jp/dav/Gotero/" {
		t.Fatalf("WebDAV URL not preserved after switching back from S3: %q", got)
	}
}
