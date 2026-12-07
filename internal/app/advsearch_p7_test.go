package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
)

func writeWP3Shot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	tt.Frame()
	img := tt.Image()
	if img == nil {
		t.Fatalf("no frame rendered for %s", name)
	}
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAdvancedSearchP7TwoColumnLiveAndStates(t *testing.T) {
	a, _ := searchApp(t)
	a.initAdvanced("")

	tt := newV1Tester(t, a.advView, 720, 560)
	tt.SetScale(2)
	tt.Frame()

	// 1. Fresh state
	for _, want := range []string{"高级搜索", "条件一改，右边马上跟着变。", "匹配", "全部", "任一", "添加条件", "更多选项", "清空", "存为搜索...", "结果会出现在这里", "双击在文库中打开"} {
		if !tt.HasText(want) {
			t.Fatalf("fresh state missing %q: %v", want, tt.Texts())
		}
	}

	// Verify two-column layout: left pane ("添加条件") sits to the left of right pane ("结果会出现在这里")
	leftRect, okL := tt.Find("添加条件")
	rightRect, okR := tt.Find("结果会出现在这里")
	if !okL || !okR || leftRect.X+leftRect.W >= rightRect.X {
		t.Fatalf("expected two-column layout (left %v < right %v)", leftRect, rightRect)
	}

	// Verify footer button order: secondary ("清空") left of primary ("存为搜索...")
	clearRect, okC := tt.Find("清空")
	saveBtnRect, okS := tt.Find("存为搜索...")
	if !okC || !okS || clearRect.X >= saveBtnRect.X {
		t.Fatalf("expected secondary button left of primary button (clear %v, save %v)", clearRect, saveBtnRect)
	}

	// 2. Live throttled search on typing
	if err := tt.Click("值"); err != nil {
		t.Fatal(err)
	}
	tt.Type("espejos")
	tt.Frame()
	if a.srch.adv.ran {
		t.Fatal("search ran immediately before debounce elapsed")
	}
	tt.Advance(advSearchDelay + 20*time.Millisecond)
	tt.Frame()
	if !a.srch.adv.ran || len(a.srch.adv.results) != 1 || a.srch.adv.results[0].Title != "La casa de los espejos" {
		t.Fatalf("debounced live search results = %+v (ran=%v)", a.srch.adv.results, a.srch.adv.ran)
	}
	if !tt.HasText("1 个条目") {
		t.Fatalf("missing live count '1 个条目': %v", tt.Texts())
	}

	// 3. Multi-condition no-results state & switch-to-any recovery
	if err := tt.Click("添加条件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.srch.adv.conds) != 2 {
		t.Fatalf("expected 2 conditions, got %d", len(a.srch.adv.conds))
	}
	a.srch.adv.conds[0] = advCond{cond: "title", op: "contains", val: "espejos", unit: "days"}
	a.srch.adv.conds[1] = advCond{cond: "title", op: "contains", val: "relojero", unit: "days"}
	a.srch.adv.syncAll()
	a.syncAdvanced()
	tt.Frame()
	if !tt.HasText("0 个条目") || !tt.HasText("没有条目同时满足这 2 个条件") || !tt.HasText("改成任一") {
		t.Fatalf("no-results state missing expected copy: %v", tt.Texts())
	}
	if err := tt.Click("改成任一"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.srch.adv.any || len(a.srch.adv.results) != 2 || !tt.HasText("2 个条目") {
		t.Fatalf("switch to any failed: any=%v results=%+v", a.srch.adv.any, a.srch.adv.results)
	}

	// Light screenshot with live results
	writeWP3Shot(t, tt, "p7-wp3-advsearch-light.png")

	// Dark screenshot with live results
	tt.SetDark(true)
	tt.Frame()
	writeWP3Shot(t, tt, "p7-wp3-advsearch-dark.png")
	tt.SetDark(false)
	tt.Frame()

	// 4. Collapsible more options
	if err := tt.Click("更多选项"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, opt := range []string{"搜索子分类", "只显示根级条目", "包含匹配项的上级和子条目"} {
		if !tt.HasText(opt) {
			t.Fatalf("expanded options missing %q: %v", opt, tt.Texts())
		}
	}

	// 5. Inline save bar ("存为搜索..." -> "存成" + "取消" + "存到侧栏")
	if err := tt.Click("存为搜索..."); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.srch.adv.naming || !tt.HasText("存成") || !tt.HasText("取消") || !tt.HasText("存到侧栏") {
		t.Fatalf("inline save bar missing: naming=%v texts=%v", a.srch.adv.naming, tt.Texts())
	}
	cancelRect, okCancel := tt.Find("取消")
	saveBarRect, okSaveBar := tt.Find("存到侧栏")
	if !okCancel || !okSaveBar || cancelRect.X >= saveBarRect.X {
		t.Fatalf("save bar button order wrong: cancel %v save %v", cancelRect, saveBarRect)
	}
	a.srch.adv.draft = "Espejos o Relojero"
	a.srch.adv.sig().draft.Set(a.srch.adv.draft)
	tt.Frame()
	if err := tt.Click("存到侧栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cur := a.sig().cur.Peek()
	if a.srch.adv.naming || a.srch.adv.key == "" || cur.kind != "search" || cur.name != "Espejos o Relojero" {
		t.Fatalf("inline save did not store/open search: adv=%+v cur=%+v", &a.srch.adv, cur)
	}

	// 6. Clear resets back to fresh state when not editing
	a.initAdvanced("")
	a.srch.adv.conds[0].val = "espejos"
	a.srch.adv.syncAll()
	a.syncAdvanced()
	tt.Frame()
	if !tt.HasText("1 个条目") {
		t.Fatalf("expected 1 item before clear: %v", tt.Texts())
	}
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.srch.adv.ran || !tt.HasText("结果会出现在这里") {
		t.Fatalf("clear did not reset to fresh state: ran=%v texts=%v", a.srch.adv.ran, tt.Texts())
	}

	// 7. English locale check
	defer func() {
		i18n.SetLocale(i18n.DefaultLocale)
		bumpRev(a.sig().langRev)
	}()
	i18n.SetLocale(i18n.EnUS)
	bumpRev(a.sig().langRev)
	tt.Frame()
	for _, wantEn := range []string{"Advanced Search", "Results update live as you edit conditions.", "Match", "Add Condition", "Clear", "Save Search...", "Results will appear here"} {
		if !tt.HasText(wantEn) {
			t.Fatalf("en-US missing %q: %v", wantEn, tt.Texts())
		}
	}
}
