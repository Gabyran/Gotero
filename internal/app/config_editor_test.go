package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
)

func TestIsSensitivePrefKey(t *testing.T) {
	sensitive := []string{
		"sync.webdav.password",
		"sync.webdav.username",
		"sync.s3.accessKeyId",
		"sync.s3.secretAccessKey",
		"ai.apiKey",
		"ai.providers",
		"translate.secret",
		"langtr.key.deepl.key",
		"jrank.easyscholarKey",
		"search.googleBooksKey",
		"capture.pairedClients",
		"custom.TOKEN",
		"service.AuthHeader",
		"vault.credential",
		"tls.privateKey",
		"vendor.api_key",
		"provider.key",
	}
	for _, k := range sensitive {
		if !isSensitivePrefKey(k) {
			t.Errorf("isSensitivePrefKey(%q) = false, want true", k)
		}
	}

	safe := []string{
		"",
		"general.colorScheme",
		"cite.style",
		"attachmentRenameTemplate",
		"keys.search",
		"extensions.gotero.readerKeys.reader.toolSelect",
		"citekey.format",
		"ui.density",
	}
	for _, k := range safe {
		if isSensitivePrefKey(k) {
			t.Errorf("isSensitivePrefKey(%q) = true, want false", k)
		}
	}
}

func TestFilterConfigEntries(t *testing.T) {
	all := []configPrefEntry{
		{Key: "zeta.pref", Value: "last"},
		{Key: "ai.apiKey", Value: "sk-plain-secret-999", Sensitive: true},
		{Key: "alpha.pref", Value: "HelloWorld"},
		{Key: "sync.webdav.password", Value: "dav-secret-123"},
	}

	gotAll := filterConfigEntries(all, "")
	wantKeys := []string{"ai.apiKey", "alpha.pref", "sync.webdav.password", "zeta.pref"}
	if len(gotAll) != len(wantKeys) {
		t.Fatalf("len = %d, want %d: %+v", len(gotAll), len(wantKeys), gotAll)
	}
	for i, k := range wantKeys {
		if gotAll[i].Key != k {
			t.Errorf("index %d key = %q, want %q", i, gotAll[i].Key, k)
		}
	}
	for _, e := range gotAll {
		if e.Key == "ai.apiKey" || e.Key == "sync.webdav.password" {
			if !e.Sensitive || e.Value != configMaskedValue {
				t.Errorf("sensitive entry %q not masked: %+v", e.Key, e)
			}
		}
	}

	byKey := filterConfigEntries(all, "ALPHA")
	if len(byKey) != 1 || byKey[0].Key != "alpha.pref" {
		t.Fatalf("filter by key got %+v, want [alpha.pref]", byKey)
	}

	byVal := filterConfigEntries(all, "helloworld")
	if len(byVal) != 1 || byVal[0].Key != "alpha.pref" {
		t.Fatalf("filter by non-sensitive value got %+v, want [alpha.pref]", byVal)
	}

	secretProbe := filterConfigEntries(all, "sk-plain-secret")
	if len(secretProbe) != 0 {
		t.Fatalf("filter leaked sensitive value match: %+v", secretProbe)
	}
	davProbe := filterConfigEntries(all, "dav-secret")
	if len(davProbe) != 0 {
		t.Fatalf("filter leaked derived sensitive value match: %+v", davProbe)
	}
}

func focusConfigField(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatalf("text field %q not found; texts=%v", label, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	tt.Frame()
}

func TestSettingsConfigEditorFlowAndSensitiveMasking(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	a := prefsTestApp(t)
	for k, v := range map[string]string{
		"aa.beta.pref":         "world-value",
		"aa.alpha.pref":        "hello-value",
		"aa.gamma.search":      "needle-match-tokenless",
		"sync.webdav.password": "super-secret-dav-pw",
		"ai.apiKey":            "sk-live-secret-999",
		"translate.secret":     "tr-secret-xyz",
	} {
		if err := a.st.SetPref(k, v); err != nil {
			t.Fatal(err)
		}
	}
	a.set.pane = paneAdvanced
	tt := newV1Tester(t, a.settingsView, 760, 720)
	st2cSettle(tt, 2)

	tt.Scroll(ui.Point{X: 460, Y: 400}, 0, 500)
	st2cSettle(tt, 2)

	if !tt.HasText("配置编辑器…") {
		t.Fatalf("advanced settings missing 配置编辑器… entry: %v", tt.Texts())
	}
	if err := tt.Click("配置编辑器…"); err != nil {
		t.Fatalf("click 配置编辑器…: %v", err)
	}
	tt.Frame()

	if !tt.HasText("修改高级配置可能影响稳定性") || !tt.HasText("接受风险并继续") {
		t.Fatalf("risk warning dialog missing expected texts: %v", tt.Texts())
	}
	if tt.HasText("aa.alpha.pref") {
		t.Fatalf("preference list leaked before accepting risk: %v", tt.Texts())
	}

	if err := tt.Click("接受风险并继续"); err != nil {
		t.Fatalf("click 接受风险并继续: %v", err)
	}
	tt.Frame()

	rAlpha, okA := tt.Find("aa.alpha.pref")
	rBeta, okB := tt.Find("aa.beta.pref")
	rGamma, okG := tt.Find("aa.gamma.search")
	if !okA || !okB || !okG {
		t.Fatalf("expected seeded prefs in list: ok=(%v,%v,%v) texts=%v", okA, okB, okG, tt.Texts())
	}
	if !(rAlpha.Y < rBeta.Y && rBeta.Y < rGamma.Y) {
		t.Fatalf("prefs not sorted lexicographically by key: alpha=%+v beta=%+v gamma=%+v", rAlpha, rBeta, rGamma)
	}

	joined := strings.Join(tt.Texts(), "\n")
	for _, secret := range []string{"super-secret-dav-pw", "sk-live-secret-999", "tr-secret-xyz"} {
		if strings.Contains(joined, secret) {
			t.Fatalf("plaintext secret %q leaked in config editor UI", secret)
		}
	}
	if !tt.HasText("••••••") {
		t.Fatalf("expected masked value •••••• for sensitive prefs: %v", tt.Texts())
	}

	focusConfigField(t, tt, "搜索偏好")
	tt.Type("sk-live-secret")
	tt.Frame()
	if !tt.HasText("没有匹配的偏好设置") {
		t.Fatalf("searching sensitive plaintext should return empty state: %v", tt.Texts())
	}

	focusConfigField(t, tt, "搜索偏好")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Type("aa.beta")
	tt.Frame()
	if !tt.HasText("aa.beta.pref") || tt.HasText("aa.alpha.pref") {
		t.Fatalf("key filter failed: %v", tt.Texts())
	}

	focusConfigField(t, tt, "搜索偏好")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Type("needle-match-tokenless")
	tt.Frame()
	if !tt.HasText("aa.gamma.search") || tt.HasText("aa.beta.pref") {
		t.Fatalf("non-sensitive value filter failed: %v", tt.Texts())
	}

	focusConfigField(t, tt, "搜索偏好")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()

	if err := tt.Click("aa.alpha.pref"); err != nil {
		t.Fatalf("select aa.alpha.pref: %v", err)
	}
	tt.Frame()

	focusConfigField(t, tt, "编辑偏好值")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("updated-alpha-val")
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("click 保存: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref("aa.alpha.pref", ""); got != "updated-alpha-val" {
		t.Fatalf("persisted pref aa.alpha.pref = %q, want updated-alpha-val", got)
	}
	if !tt.HasText("updated-alpha-val") {
		t.Fatalf("updated value not shown in list: %v", tt.Texts())
	}

	if err := tt.Click("重置"); err != nil {
		t.Fatalf("click 重置: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref("aa.alpha.pref", "MISSING"); got != "MISSING" {
		t.Fatalf("reset pref aa.alpha.pref still exists with value %q", got)
	}

	focusConfigField(t, tt, "新增偏好键")
	tt.Type("aa.custom.added")
	focusConfigField(t, tt, "新增偏好值")
	tt.Type("added-value")
	if err := tt.Click("新增"); err != nil {
		t.Fatalf("click 新增: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref("aa.custom.added", ""); got != "added-value" {
		t.Fatalf("added pref = %q, want added-value", got)
	}

	focusConfigField(t, tt, "新增偏好键")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("custom.secret")
	focusConfigField(t, tt, "新增偏好值")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("should-not-write")
	if err := tt.Click("新增"); err != nil {
		t.Fatalf("click 新增 for sensitive key: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref("custom.secret", "MISSING"); got != "MISSING" {
		t.Fatalf("sensitive key custom.secret was written: %q", got)
	}

	focusConfigField(t, tt, "搜索偏好")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("sync.webdav.password")
	tt.Frame()
	if err := tt.Click("sync.webdav.password"); err != nil {
		t.Fatalf("select sync.webdav.password: %v", err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTextField, "编辑偏好值"); ok {
		t.Fatalf("sensitive key exposed an editable value field")
	}
	if !tt.HasText("••••••") {
		t.Fatalf("sensitive detail missing mask: %v", tt.Texts())
	}
	if slices.Contains(tt.Texts(), "super-secret-dav-pw") {
		t.Fatalf("sensitive detail leaked plaintext password")
	}

	if err := tt.Click("完成"); err != nil {
		t.Fatalf("click 完成: %v", err)
	}
	tt.Frame()
	if tt.HasText("搜索偏好") {
		t.Fatalf("config editor did not close after clicking 完成")
	}
}

func TestSettingsConfigEditorEnUSBilingual(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a := prefsTestApp(t)
	if err := a.st.SetPref("aa.en.sample", "initial"); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref("ai.apiKey", "sk-en-secret"); err != nil {
		t.Fatal(err)
	}
	a.set.pane = paneAdvanced
	tt := newV1Tester(t, a.settingsView, 760, 720)
	st2cSettle(tt, 2)

	tt.Scroll(ui.Point{X: 460, Y: 400}, 0, 500)
	st2cSettle(tt, 2)

	if !tt.HasText("Config Editor…") {
		t.Fatalf("en-US advanced settings missing Config Editor…: %v", tt.Texts())
	}
	if err := tt.Click("Config Editor…"); err != nil {
		t.Fatalf("click Config Editor…: %v", err)
	}
	tt.Frame()

	if !tt.HasText("Accept the Risk and Continue") {
		t.Fatalf("en-US risk gate missing Accept the Risk and Continue: %v", tt.Texts())
	}
	if err := tt.Click("Accept the Risk and Continue"); err != nil {
		t.Fatalf("click Accept the Risk and Continue: %v", err)
	}
	tt.Frame()

	for _, want := range []string{"Config Editor", "Done", "Add", "aa.en.sample", "ai.apiKey", "••••••", "Read-only"} {
		if !tt.HasText(want) {
			t.Fatalf("en-US config editor missing %q: %v", want, tt.Texts())
		}
	}
	if slices.Contains(tt.Texts(), "sk-en-secret") {
		t.Fatalf("en-US config editor leaked sensitive value")
	}

	if err := tt.Click("aa.en.sample"); err != nil {
		t.Fatalf("select aa.en.sample: %v", err)
	}
	tt.Frame()
	focusConfigField(t, tt, "Edit preference value")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("english-saved")
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("click Save: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref("aa.en.sample", ""); got != "english-saved" {
		t.Fatalf("persisted aa.en.sample = %q, want english-saved", got)
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatalf("click Done: %v", err)
	}
	tt.Frame()
}
