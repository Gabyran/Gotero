package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadRepoChangelog(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "CHANGELOG.md"))
	if err != nil {
		t.Fatalf("read repo CHANGELOG.md: %v", err)
	}
	return string(b)
}

func TestParseChangelogSection(t *testing.T) {
	md := loadRepoChangelog(t)

	rel, ok := parseChangelogSection(md, "0.1.3")
	if !ok {
		t.Fatal("expected 0.1.3 section in CHANGELOG.md")
	}
	if rel.Version != "0.1.3" || rel.Date != "2026-12-06" {
		t.Fatalf("got version=%q date=%q, want 0.1.3 / 2026-12-06", rel.Version, rel.Date)
	}
	if !strings.Contains(rel.Notes, "主窗口菜单栏与设置入口") || strings.Contains(rel.Notes, "## [0.1.2]") {
		t.Fatalf("unexpected 0.1.3 notes slice: %q", rel.Notes)
	}

	// Prefix v and prerelease versions also match.
	relV, ok := parseChangelogSection(md, "v0.1.2")
	if !ok || relV.Version != "0.1.2" || !strings.Contains(relV.Notes, "保版式 PDF 全文翻译") {
		t.Fatalf("v0.1.2 parse failed: ok=%v rel=%+v", ok, relV)
	}
	relBeta, ok := parseChangelogSection(md, "0.1.0-beta.4")
	if !ok || relBeta.Version != "0.1.0-beta.4" || relBeta.Date != "2026-12-05" {
		t.Fatalf("0.1.0-beta.4 parse failed: ok=%v rel=%+v", ok, relBeta)
	}

	if _, ok := parseChangelogSection(md, "9.9.9"); ok {
		t.Fatal("missing version should not match")
	}

	latest, ok := latestChangelogSection(md)
	if !ok || latest.Version == "" || strings.TrimSpace(latest.Notes) == "" {
		t.Fatalf("latest section missing: ok=%v latest=%+v", ok, latest)
	}
}

func TestIsVersionUpgrade(t *testing.T) {
	cases := []struct {
		prev, cur string
		want      bool
	}{
		{"0.1.2", "0.1.3", true},
		{"v0.1.2", "v0.1.3", true},
		{"0.1.0-beta.3", "0.1.0-beta.4", true},
		{"0.1.0-beta.4", "0.1.1", true},
		{"0.1.0-beta.4", "0.1.0", true},
		{"0.1.3", "0.1.3", false},
		{"0.1.3", "0.1.2", false},
		{"0.1.1", "0.1.0-beta.4", false},
		{"0.1.2", "0.1.3-dev", false}, // prerelease of 0.1.3 is > 0.1.2 in semver; dev filtered earlier by isDevAppVersion
		{"", "0.1.3", false},
		{"invalid", "0.1.3", false},
	}
	for _, tc := range cases {
		if tc.cur == "0.1.3-dev" {
			// Verify dev guard separately.
			if !isDevAppVersion(tc.cur) {
				t.Fatalf("expected %q to be treated as dev version", tc.cur)
			}
			continue
		}
		if got := isVersionUpgrade(tc.prev, tc.cur); got != tc.want {
			t.Errorf("isVersionUpgrade(%q, %q) = %v, want %v", tc.prev, tc.cur, got, tc.want)
		}
	}
}

func TestWhatsNewTriggerLifecycle(t *testing.T) {
	prevMD := embeddedChangelogMarkdown()
	defer SetEmbeddedChangelog(prevMD)
	SetEmbeddedChangelog(loadRepoChangelog(t))

	a := testApp(t)
	a.versionFn = func() string { return "0.1.2" }

	// 1. Fresh install: records version silently without opening splash.
	if a.checkWhatsNewOnLaunch() {
		t.Fatal("fresh install should not pop whatsNew modal")
	}
	if a.whatsNew.open {
		t.Fatal("whatsNew.open should stay false on fresh install")
	}
	if got := a.st.Pref(prefUpdatesLastSeenVersion, ""); got != "0.1.2" {
		t.Fatalf("lastSeenVersion = %q, want 0.1.2", got)
	}

	// 2. Same version relaunch: stays closed.
	if a.checkWhatsNewOnLaunch() {
		t.Fatal("same version should not pop whatsNew modal")
	}

	// 3. Upgrade 0.1.2 -> 0.1.3: opens once and immediately persists 0.1.3.
	a.versionFn = func() string { return "0.1.3" }
	if !a.checkWhatsNewOnLaunch() {
		t.Fatal("upgrade 0.1.2 -> 0.1.3 should pop whatsNew modal")
	}
	if !a.whatsNew.open || a.whatsNew.manual {
		t.Fatalf("unexpected whatsNew state: %+v", a.whatsNew)
	}
	if a.whatsNew.prevVersion != "0.1.2" || a.whatsNew.version != "0.1.3" || a.whatsNew.date != "2026-12-06" {
		t.Fatalf("unexpected whatsNew metadata: %+v", a.whatsNew)
	}
	if got := a.st.Pref(prefUpdatesLastSeenVersion, ""); got != "0.1.3" {
		t.Fatalf("lastSeenVersion after upgrade = %q, want 0.1.3", got)
	}

	// 4. Subsequent launch on 0.1.3: does not re-open.
	a.whatsNew.open = false
	if a.checkWhatsNewOnLaunch() {
		t.Fatal("same version after seen should not pop again")
	}

	// 5. Downgrade 0.1.3 -> 0.1.2: does not pop.
	a.versionFn = func() string { return "0.1.2" }
	if a.checkWhatsNewOnLaunch() {
		t.Fatal("downgrade should not pop whatsNew modal")
	}

	// 6. Dev build: does not pop.
	a.versionFn = func() string { return "0.2.0-dev" }
	if a.checkWhatsNewOnLaunch() {
		t.Fatal("dev build should not pop whatsNew modal")
	}

	// 7. Missing changelog section for upgraded version: does not pop.
	_ = a.st.SetPref(prefUpdatesLastSeenVersion, "0.1.3")
	a.versionFn = func() string { return "0.9.9" }
	if a.checkWhatsNewOnLaunch() {
		t.Fatal("version absent from CHANGELOG.md should not auto-pop")
	}
}

func TestUpdaterRelaunchSeedsLastSeenVersion(t *testing.T) {
	a := testApp(t)
	mb := &mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.2.0",
				Notes:   "### 测试\n- 更新条目",
				Install: func(context.Context, func(int64, int64)) error { return nil },
			}, nil
		},
	}
	a.setUpdaterBackend(mb)
	if err := a.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.updater().Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !a.updater().Relaunch() || mb.relaunchHits.Load() != 1 {
		t.Fatal("expected relaunch to succeed")
	}
	if got := a.st.Pref(prefUpdatesLastSeenVersion, ""); got == "" {
		t.Fatal("expected Relaunch to seed updates.lastSeenVersion when previously empty")
	}
}

func TestWhatsNewModalUIAndActions(t *testing.T) {
	prevMD := embeddedChangelogMarkdown()
	defer SetEmbeddedChangelog(prevMD)
	SetEmbeddedChangelog(loadRepoChangelog(t))

	a := testApp(t)
	var opened []string
	a.openURL = func(u string) error {
		opened = append(opened, u)
		return nil
	}
	_ = a.st.SetPref(prefUpdatesLastSeenVersion, "0.1.2")
	a.versionFn = func() string { return "0.1.3" }
	if !a.checkWhatsNewOnLaunch() {
		t.Fatal("expected whatsNew to open on upgrade")
	}

	tt := newV1Tester(t, a.rootView, 960, 680)
	tt.SetScale(2)
	settle(tt, 6)

	for _, want := range []string{
		"已更新至 v0.1.3",
		"已更新",
		"v0.1.2",
		"v0.1.3",
		"2026-12-06 发布",
		"主窗口菜单栏与设置入口",
		"Gotero 开源免费，欢迎支持或反馈",
		"给个 Star",
		"提 Issue",
		"完整更新日志",
		"开始使用",
	} {
		if !tt.HasText(want) {
			t.Fatalf("whatsNew modal missing %q; texts=%v", want, tt.Texts())
		}
	}
	saveWP5Shot(t, tt, "whats-new-light.png")

	// Dark mode rendering verification (ensure community buttons switch to dark surface, not stale white).
	tt.SetDark(true)
	tt.Frame()
	if r, ok := tt.Find("给个 Star"); !ok {
		t.Fatal("missing 给个 Star button in dark mode")
	} else {
		img := tt.Image()
		// Sample inside the left edge of the button at 2x scale.
		px := img.RGBAAt(int((r.X+4)*2), int((r.Y+4)*2))
		if px.R > 80 || px.G > 80 || px.B > 80 {
			t.Fatalf("dark mode star button background too bright: #%02x%02x%02x", px.R, px.G, px.B)
		}
	}
	saveWP5Shot(t, tt, "whats-new-dark.png")
	tt.SetDark(false)
	tt.Frame()

	// Click Star, Issue, and Full Changelog links.
	if err := tt.Click("给个 Star"); err != nil {
		t.Fatalf("click star: %v", err)
	}
	tt.Frame()
	if err := tt.Click("提 Issue"); err != nil {
		t.Fatalf("click issue: %v", err)
	}
	tt.Frame()
	if err := tt.Click("完整更新日志"); err != nil {
		t.Fatalf("click releases: %v", err)
	}
	tt.Frame()

	wantURLs := []string{goteroRepoURL, goteroIssuesURL, goteroReleasesURL}
	if len(opened) != len(wantURLs) {
		t.Fatalf("opened URLs = %v, want %v", opened, wantURLs)
	}
	for i, w := range wantURLs {
		if opened[i] != w {
			t.Fatalf("opened[%d] = %q, want %q", i, opened[i], w)
		}
	}

	// Click primary button closes the modal.
	if err := tt.Click("开始使用"); err != nil {
		t.Fatalf("click start: %v", err)
	}
	settle(tt, 6)
	if a.whatsNew.open {
		t.Fatal("whatsNew modal should close after clicking 开始使用")
	}

	// Manual reopen from About / Help shows release notes cleanly.
	a.openWhatsNewManual()
	settle(tt, 6)
	if !a.whatsNew.open || !a.whatsNew.manual {
		t.Fatalf("manual whatsNew state unexpected: %+v", a.whatsNew)
	}
	if !tt.HasText("v0.1.3 更新日志") || !tt.HasText("关闭") {
		t.Fatalf("manual whatsNew missing expected labels; texts=%v", tt.Texts())
	}

	// Verify Help menu exposes 更新日志 item.
	foundHelp := false
	for _, it := range a.helpMenuItems() {
		if it != nil && it.Label == "更新日志" {
			foundHelp = true
			break
		}
	}
	if !foundHelp {
		t.Fatal("helpMenuItems missing 更新日志")
	}
}

func TestAboutWindowChangelogButtonOpensWhatsNew(t *testing.T) {
	prevMD := embeddedChangelogMarkdown()
	defer SetEmbeddedChangelog(prevMD)
	SetEmbeddedChangelog(loadRepoChangelog(t))

	a := testApp(t)
	a.versionFn = func() string { return "0.1.3" }

	tt := newV1Tester(t, a.aboutView, 520, 440)
	settle(tt, 2)
	if err := tt.Click("更新日志"); err != nil {
		t.Fatalf("about window has no 更新日志 entry: %v; texts=%v", err, tt.Texts())
	}
	settle(tt, 2)
	drainV1UI(a)
	if !a.whatsNew.open || !a.whatsNew.manual || a.whatsNew.version != "0.1.3" {
		t.Fatalf("about 更新日志 did not open the manual changelog: %+v", a.whatsNew)
	}
	if !a.whatsNewSig().open.Peek() {
		t.Fatal("whatsNew open signal not set after clicking 更新日志 in about window")
	}
}
