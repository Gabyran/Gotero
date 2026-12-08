package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/jrank"
	"gotero/internal/store"
)

func findAccessByName(nodes []ui.AccessInfo, name string) (ui.AccessInfo, bool) {
	for _, n := range nodes {
		if n.Name == name {
			return n, true
		}
	}
	return ui.AccessInfo{}, false
}

func hasAccessDescription(nodes []ui.AccessInfo, substr string) bool {
	for _, n := range nodes {
		if strings.Contains(n.Description, substr) {
			return true
		}
	}
	return false
}

func TestWP1ShortcutLabelsAndLocatePath(t *testing.T) {
	a, _ := freshApp(t)
	tt := newV1Tester(t, a.mainTestView, 1240, 800)
	tt.Frame()

	texts := tt.Texts()
	if !slices.Contains(texts, "高级搜索") {
		t.Fatalf("statusbar missing 高级搜索: %v", texts)
	}
	if !tt.HasText("在线定位") {
		t.Fatalf("toolbar missing 在线定位: %v", texts)
	}
	if n, ok := findAccessByName(tt.AccessAll(), "标签选择器操作"); !ok || n.Description != "标签排序与显示选项" {
		t.Fatalf("tagpanel-more access = %+v (ok=%v)", n, ok)
	}
	if n, ok := findAccessByName(tt.AccessAll(), "视图组"); !ok || n.Description != "表格列布局预设：切换、保存、重命名或删除" {
		t.Fatalf("viewGroupButton access = %+v (ok=%v)", n, ok)
	}

	var foundSearchCmd bool
	for _, cmd := range a.commands() {
		if cmd.ID == "search" {
			foundSearchCmd = true
			if cmd.Title != "全局速搜面板" {
				t.Fatalf("command search title = %q, want 全局速搜面板", cmd.Title)
			}
		}
	}
	if !foundSearchCmd {
		t.Fatal("missing search command")
	}

	if acc := menuAccelerator(a.editMenuItems(), "全局速搜面板…"); acc != "CmdOrCtrl+Alt+F" {
		t.Fatalf("edit menu 全局速搜面板… accelerator = %q", acc)
	}

	if qa, ok := quickActionDef("collection"); !ok || qa.Label != "添加到分类" {
		t.Fatalf("quickActionDef(collection) = %+v (ok=%v)", qa, ok)
	}

	a.locateLibraryLookup(&store.Detail{Row: store.Row{ID: 1}})
	wantStatus := "请先在设置的「高级 › 联网查询 › 图书馆定位」中填写 OpenURL 解析器网址。"
	a.mu.Lock()
	gotStatus := a.status
	a.mu.Unlock()
	if gotStatus != wantStatus {
		t.Fatalf("locateLibraryLookup status = %q, want %q", gotStatus, wantStatus)
	}
}

func TestWP1SecBacklinksAndEmptyDetail(t *testing.T) {
	if wp2bSectionIcons[secBacklinks] != "corner-down-right" {
		t.Fatalf("wp2bSectionIcons[secBacklinks] = %q, want corner-down-right", wp2bSectionIcons[secBacklinks])
	}
	if wp2bSectionIcons[secBacklinks] == wp2bSectionIcons[secRelated] {
		t.Fatalf("secBacklinks and secRelated share icon %q", wp2bSectionIcons[secBacklinks])
	}

	a, _ := freshApp(t)
	tt := newV1Tester(t, a.detailPane, 420, 480)
	tt.Frame()
	if !tt.HasText("未选择条目") {
		t.Fatalf("empty detail missing 未选择条目: %v", tt.Texts())
	}
	if !tt.HasText("单击条目查看详情，双击打开阅读") {
		t.Fatalf("empty detail missing hint: %v", tt.Texts())
	}
}

func TestWP1ColorDotsAndSearchClearTooltip(t *testing.T) {
	a, _ := searchApp(t)
	if err := a.st.SetTagColor("/精读", "#576DD9", 0); err != nil {
		t.Fatal(err)
	}
	a.srch.colors, _ = a.st.TagColors()
	a.srch.itemTags = map[int64][]store.ItemTag{1: {{Name: "/精读"}}}
	a.setQuickText("abc")

	tt := newV1Tester(t, func() {
		ui.Column().Children(func() {
			a.quickSearchBar()
			ui.Row().Children(func() {
				a.colorDots(1)
			})
		})
	}, 400, 120)
	tt.Frame()

	if n, ok := findAccessByName(tt.AccessAll(), "清除搜索"); !ok || n.Description != "清除搜索" {
		t.Fatalf("quick-search-clear access = %+v (ok=%v)", n, ok)
	}
	if n, ok := findAccessByName(tt.AccessAll(), "/精读"); !ok || n.Description != "/精读" {
		t.Fatalf("color dot access = %+v (ok=%v)", n, ok)
	}
}

func TestWP1AttachmentTooltips(t *testing.T) {
	a, _ := freshApp(t)
	tt := newV1Tester(t, func() {
		c := ui.Current()
		ui.Row().Children(func() {
			a.attIcon(c.Theme(), "application/pdf", false)
		})
	}, 200, 80)
	tt.Frame()
	if n, ok := findAccessByName(tt.AccessAll(), "附件 PDF"); !ok || n.Description != "附件：PDF" {
		t.Fatalf("attIcon access = %+v (ok=%v)", n, ok)
	}
}

type wp1FailLookup struct{}

func (wp1FailLookup) Lookup(context.Context, string, string) (jrank.Rank, bool, error) {
	return jrank.Rank{}, false, errors.New("boom")
}
func (wp1FailLookup) Verify(context.Context, string) error { return nil }

func TestWP1JRankTooltips(t *testing.T) {
	now := strconv.FormatInt(time.Now().Unix(), 10)
	missRow := store.JournalRankRow{
		Key: jrank.Key("Missing Journal", ""), Name: "Missing Journal",
		Found: false, Fetched: time.Now().Unix(),
		Data: `{"ra":` + now + `,"rk":false}`,
	}
	a := newV1App(t)
	if err := a.st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	a.jrank = jrank.NewService(&rankStubCache{rows: []store.JournalRankRow{
		rankRow("Nature", `{"o":{"sciif":"48.5","sci":"Q1","sciUp":"综合性期刊1区","sciUpTop":"综合性期刊TOP"}}`),
		rankRow("WarnJournal", `{"o":{"sciwarn":"中风险","sci":"Q3"}}`),
		missRow,
	}}, wp1FailLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.jrank.SetKey("stub")
	a.jrankSel = jrank.ParseSelection("")
	a.rowExtra = map[int64]store.RowExtra{
		1: {Fields: map[string]string{"publicationTitle": "Nature"}},
		2: {Fields: map[string]string{"publicationTitle": "WarnJournal"}},
		3: {Fields: map[string]string{"publicationTitle": "Missing Journal"}},
		4: {Fields: map[string]string{"publicationTitle": "Failed Journal"}},
	}

	// Trigger and settle failed lookup for Failed Journal.
	_ = a.jrank.Get("Failed Journal", true)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if e := a.jrank.Get("Failed Journal", false); e.Status == jrank.Failed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if e := a.jrank.Get("Failed Journal", false); e.Status != jrank.Failed {
		t.Fatalf("expected Failed status for Failed Journal, got %v", e.Status)
	}

	rows := []store.Row{
		{ID: 1, Type: "journalArticle", Title: "Normal"},
		{ID: 2, Type: "journalArticle", Title: "Warn"},
		{ID: 3, Type: "journalArticle", Title: "Miss"},
		{ID: 4, Type: "journalArticle", Title: "Fail"},
	}
	tt := newV1Tester(t, func() {
		c := ui.Current()
		ui.Column().Children(func() {
			for _, r := range rows {
				a.jrankCell(c.Theme(), r, jrankKindRank, s.Palette.TextMuted, false)
			}
		})
	}, 500, 240)
	tt.Frame()

	nodes := tt.AccessAll()
	if !hasAccessDescription(nodes, "Missing Journal · 未查到该期刊分区记录") {
		t.Fatalf("missing missing-record tooltip in %+v", nodes)
	}
	if !hasAccessDescription(nodes, "Failed Journal · 分区查询失败，右键可重新更新") {
		t.Fatalf("missing failed-lookup tooltip in %+v", nodes)
	}

	if err := tt.Hover("Q1"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("Nature · IF 48.5 · JCR Q1 · 中科院 1区 Top") {
		t.Fatalf("missing normal jrank hover tooltip in %v", tt.Texts())
	}

	if err := tt.Hover("预警"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("WarnJournal · 该期刊列入预警名单（中风险），点击右栏详情查看级别与年份") {
		t.Fatalf("missing warn pill hover tooltip in %v", tt.Texts())
	}
}

func TestWP1ProgressTitleTooltip(t *testing.T) {
	a, _ := freshApp(t)
	a.setProgressTitleEnabled(true)
	a.progressUse().byRow[1] = progressEntry{Pct: 45, Kind: store.ReadKindPDF, Pos: 9, Total: 20}
	a.progressUse().byRow[2] = progressEntry{Pct: 60, Kind: store.ReadKindPDF, Pos: 12, Total: 20}
	a.heatUse().byRow[2] = store.ReadTimeHeat{Secs: 180}
	a.heatUse().detail[2] = store.ReadTimeDetail{Secs: 180, Top: 5, Kind: store.ReadTimeKindPDF}

	tt := newV1Tester(t, func() {
		c := ui.Current()
		ui.Column().Children(func() {
			a.titleText(c.Theme(), 1, "Only Progress", s.Palette.Text, false)
			a.titleText(c.Theme(), 2, "Progress And Heat", s.Palette.Text, false)
		})
	}, 400, 120)
	tt.Frame()

	nodes := tt.AccessAll()
	if !hasAccessDescription(nodes, "读到第 9 / 20 页") {
		t.Fatalf("missing progress-only tooltip when heat==0: %+v", nodes)
	}
	if !hasAccessDescription(nodes, "读到第 12 / 20 页 · 共读了") {
		t.Fatalf("missing combined progress+heat tooltip: %+v", nodes)
	}
}
