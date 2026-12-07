package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/jrank"
	"gotero/internal/store"
)

type st2cRankCache struct{}

func (st2cRankCache) LoadJournalRanks() ([]store.JournalRankRow, error) { return nil, nil }
func (st2cRankCache) SaveJournalRank(store.JournalRankRow) error        { return nil }

type st2cRankLookup struct{}

func (st2cRankLookup) Lookup(context.Context, string, string) (jrank.Rank, bool, error) {
	return jrank.Rank{}, false, nil
}
func (st2cRankLookup) Verify(context.Context, string) error { return nil }

type st2cRankFree struct{}

func (st2cRankFree) Lookup(context.Context, string, string) (jrank.Free, bool, error) {
	return jrank.Free{}, false, nil
}

const st2cRankSkip = "WP-2d: 期刊分区页还没迁"

func rankSettingsApp(t *testing.T, withKey bool) *App {
	t.Helper()
	a := st2cApp(t)
	a.jrank = jrank.NewService(st2cRankCache{}, st2cRankLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.jrank.SetFreeClient(st2cRankFree{})
	if withKey {
		if err := a.st.SetPref(prefJRankKey, "es_secret_test_token"); err != nil {
			t.Fatal(err)
		}
		a.jrank.SetKey("es_secret_test_token")
		a.set.jrank.input = "es_secret_test_token"
		a.set.jrank.loaded = true
		a.set.jrank.msg = tr("能用，试着查了 Nature，没问题")
		a.set.jrank.kind = jrankMsgOK
	}
	a.set.pane = paneRank
	return a
}

func TestSettingsCardsRankLayoutAndSwitches(t *testing.T) {
	t.Skip(st2cRankSkip)
	a := rankSettingsApp(t, true)
	tt := newV1Tester(t, a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{
		"期刊分区",
		"列表里多一列，一眼看出期刊几区、影响因子多少。",
		"启用 期刊分区",
		"数据从哪来",
		"OpenAlex",
		"easyScholar",
		"已连上",
		"换密钥…",
		"列表里显示哪些",
		"国内",
		"国际",
		"商学院",
		"自定义",
		"自动",
		"新条目进库时自动查一次",
		"把结果写进「其他」字段",
		"批量更新",
		"立即更新",
	} {
		if !tt.HasText(want) {
			t.Fatalf("rank settings missing %q: %v", want, tt.Texts())
		}
	}

	// OpenAlex switch must be visible on the first 760x560 screen and be a RoleSwitch.
	swInfo, ok := tt.AccessByRole(ui.RoleSwitch, "OpenAlex")
	if !ok {
		t.Fatalf("expected RoleSwitch for OpenAlex")
	}
	if swInfo.Bounds.Y+swInfo.Bounds.H > 560 {
		t.Fatalf("OpenAlex switch not visible in first 760x560 screen: bounds=%+v", swInfo.Bounds)
	}
	if _, ok := tt.AccessByRole(ui.RoleCheckBox, "OpenAlex"); ok {
		t.Fatalf("OpenAlex should use Switch, not CheckBox")
	}
	for _, swLabel := range []string{"新条目进库时自动查一次", "把结果写进「其他」字段"} {
		if _, ok := tt.AccessByRole(ui.RoleSwitch, swLabel); !ok {
			t.Fatalf("expected RoleSwitch for %q", swLabel)
		}
	}

	// Click OpenAlex label to toggle switch and persist pref.
	if !a.jrankFreeOn() {
		t.Fatal("OpenAlex should default to on")
	}
	if err := tt.Click("OpenAlex"); err != nil {
		t.Fatalf("click OpenAlex label: %v", err)
	}
	tt.Frame()
	if a.jrankFreeOn() {
		t.Fatal("OpenAlex label click did not turn switch off")
	}
	if got := a.st.Pref(prefJRankFree, ""); got != "false" {
		t.Fatalf("prefJRankFree = %q, want false", got)
	}
	if err := tt.Click("OpenAlex"); err != nil {
		t.Fatalf("click OpenAlex label back on: %v", err)
	}
	tt.Frame()
	if !a.jrankFreeOn() {
		t.Fatal("OpenAlex label click did not turn switch back on")
	}

	// Scroll down inside the 760x560 window to test lower switches ("自动").
	tt.Scroll(ui.Point{X: 460, Y: 300}, 0, 260)
	tt.Frame()

	// Click auto-write Extra label to toggle switch and persist pref.
	if a.jrankExtraOn() {
		t.Fatal("writeExtra should default to false")
	}
	if err := tt.Click("把结果写进「其他」字段"); err != nil {
		t.Fatalf("click extra label: %v", err)
	}
	tt.Frame()
	if !a.jrankExtraOn() || a.st.Pref(prefJRankExtra, "") != "true" {
		t.Fatalf("writeExtra did not persist true: on=%v pref=%q", a.jrankExtraOn(), a.st.Pref(prefJRankExtra, ""))
	}
}

func TestSettingsCardsRankKeyEditor(t *testing.T) {
	t.Skip(st2cRankSkip)
	a := rankSettingsApp(t, true)
	tt := newV1Tester(t, a.settingsView, 760, 560)
	tt.Frame()

	// Secret key must never be printed in visible text.
	joined := strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, "es_secret_test_token") {
		t.Fatalf("secret key leaked in rendered text: %s", joined)
	}

	if err := tt.Click("换密钥…"); err != nil {
		t.Fatalf("click 换密钥…: %v", err)
	}
	tt.Frame()

	for _, want := range []string{"easyScholar 密钥", "保存", "去拿密钥", "取消"} {
		if !tt.HasText(want) {
			t.Fatalf("key editor missing %q: %v", want, tt.Texts())
		}
	}
	joined = strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, "es_secret_test_token") {
		t.Fatalf("secret key leaked when editing: %s", joined)
	}

	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click 取消: %v", err)
	}
	tt.Frame()
	if !tt.HasText("已连上") || !tt.HasText("换密钥…") {
		t.Fatalf("canceling key edit did not collapse row: %v", tt.Texts())
	}
}

func TestSettingsCardsRankFieldChipsAndActions(t *testing.T) {
	t.Skip(st2cRankSkip)
	a := rankSettingsApp(t, true)
	tt := newV1Tester(t, a.settingsView, 760, 560)
	tt.Frame()

	defaultSel := a.jrankSelection()
	defaultCount := 0
	for _, sp := range jrank.Specs() {
		if defaultSel[sp.Key] {
			defaultCount++
		}
	}
	if !tt.HasText(trf("已选 %d 个", defaultCount)) {
		t.Fatalf("expected default count %d in texts: %v", defaultCount, tt.Texts())
	}

	if err := tt.Click("北大核心"); err != nil {
		t.Fatalf("click 北大核心 chip: %v", err)
	}
	tt.Frame()
	if a.jrankSelection().On("pku") {
		t.Fatal("北大核心 chip click did not turn it off")
	}
	if !tt.HasText(trf("已选 %d 个", defaultCount-1)) {
		t.Fatalf("count did not decrement: %v", tt.Texts())
	}

	if err := tt.Click("全选"); err != nil {
		t.Fatalf("click 全选: %v", err)
	}
	tt.Frame()
	total := len(jrank.Specs())
	if !tt.HasText(trf("已选 %d 个", total)) {
		t.Fatalf("select all count = %v, want %d", tt.Texts(), total)
	}
	for _, sp := range jrank.Specs() {
		if !a.jrankSelection().On(sp.Key) {
			t.Fatalf("spec %q not enabled after 全选", sp.Key)
		}
	}

	if err := tt.Click("恢复默认"); err != nil {
		t.Fatalf("click 恢复默认: %v", err)
	}
	tt.Frame()
	if !tt.HasText(trf("已选 %d 个", defaultCount)) {
		t.Fatalf("restore defaults count mismatch: %v", tt.Texts())
	}
}

func TestSettingsCardsRankEnUS(t *testing.T) {
	t.Skip(st2cRankSkip)
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a := rankSettingsApp(t, true)
	tt := newV1Tester(t, a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{"Journal Rank", "Data Sources", "Displayed Metrics", "Domestic", "International", "Business", "Custom", "Batch Update"} {
		if !tt.HasText(want) {
			t.Fatalf("en-US rank pane missing %q: %v", want, tt.Texts())
		}
	}
	for _, s := range tt.Texts() {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("en-US rank pane contains Han text: %q", s)
			}
		}
	}
}

type rankBlockingLookup struct {
	gate chan struct{}
}

func (l rankBlockingLookup) Lookup(ctx context.Context, _, _ string) (jrank.Rank, bool, error) {
	select {
	case <-l.gate:
	case <-ctx.Done():
		return jrank.Rank{}, false, ctx.Err()
	}
	return jrank.Rank{}, false, nil
}

func (rankBlockingLookup) Verify(context.Context, string) error { return nil }

func TestSettingsCardsRankBatchStates(t *testing.T) {
	t.Skip(st2cRankSkip)
	gate := make(chan struct{})
	t.Cleanup(func() { close(gate) })

	a := st2cApp(t)
	a.jrank = jrank.NewService(st2cRankCache{}, rankBlockingLookup{gate: gate}, nil)
	t.Cleanup(a.jrank.Close)
	a.jrank.SetKey("stub")
	a.jrank.StartBatch([]jrank.Venue{{Name: "Alpha"}, {Name: "Beta"}})
	defer a.jrank.DiscardBatch()

	a.set.pane = paneRank
	tt := newV1Tester(t, a.settingsView, 760, 1200)
	tt.Frame()

	for _, want := range []string{"正在更新：", "停下来", "查过的期刊会记住 180 天"} {
		if !tt.HasText(want) {
			t.Fatalf("batch running UI missing %q: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("停下来"); err != nil {
		t.Fatalf("click 停下来: %v", err)
	}
	tt.Frame()
	if !tt.HasText("继续") || !tt.HasText("不要了") {
		t.Fatalf("batch paused UI missing resume/discard: %v", tt.Texts())
	}
}

func TestWP13Screenshots(t *testing.T) {
	if os.Getenv("GOTERO_WP13_SHOTS") == "" {
		t.Skip("set GOTERO_WP13_SHOTS=1 to write WP-13 verification screenshots")
	}
	t.Skip(st2cRankSkip)
	outDir := filepath.Join("..", "..", "screenshots")

	a := rankSettingsApp(t, true)
	tt := newV1Tester(t, a.settingsView, 760, 560)
	tt.SetScale(2)
	st2cShot(t, tt, outDir, "wp13-rank-light.png")

	tt.SetDark(true)
	st2cShot(t, tt, outDir, "wp13-rank-dark.png")
}
