//go:build mygo_v0_pending

package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/flowdoc"
	"gotero/internal/store"
)

func progressAttachment(t *testing.T, a *App, parent int64, key, ct string) int64 {
	t.Helper()
	if err := a.st.Exec(`INSERT INTO items(key, library, type, parent, version, synced, deleted, added, modified, title, creators_sort, date, listable)
		VALUES(?,1,'attachment',?,1,1,0,'2024-01-01 00:00:00','2024-01-01 00:00:00',?,'','',0)`, key, parent, key); err != nil {
		t.Fatal(err)
	}
	id, err := a.st.ItemIDByKey(1, key)
	if err != nil || id == 0 {
		t.Fatalf("item %s: %d %v", key, id, err)
	}
	if err := a.st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,?,0,?,'storage:x')`, id, parent, ct); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestProgressColumnOnByDefaultAndTogglePersists(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	if !a.columnVisible(progressKind) {
		t.Fatal("阅读进度列默认没显示")
	}
	a.toggleColumn(progressKind)
	if a.columnVisible(progressKind) {
		t.Fatal("列没关掉")
	}
	if got := a.st.Pref(prefProgressCol, ""); got != "0" {
		t.Fatalf("pref %q", got)
	}
	a.colOn = nil
	a.loadColumns()
	if a.columnVisible(progressKind) {
		t.Fatal("重开之后列又冒出来了")
	}
	a.toggleColumn(progressKind)
	a.colOn = nil
	a.loadColumns()
	if !a.columnVisible(progressKind) {
		t.Fatal("重新打开之后列没回来")
	}
}

func TestProgressOnlyGrows(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	item := f.item["ITEMAAAA"]
	a.progressRecord("ATTAAAAA", store.ReadKindPDF, 30, 100)
	if p := a.progressOf(item); p.Pct != 30 || p.Pos != 30 || p.Total != 100 {
		t.Fatalf("progress %+v", p)
	}
	a.progressRecord("ATTAAAAA", store.ReadKindPDF, 12, 100)
	p := a.progressOf(item)
	if p.Pct != 30 || p.Pos != 30 {
		t.Fatalf("进度倒退了 %+v", p)
	}
	a.progressRecord("ATTAAAAA", store.ReadKindPDF, 100, 100)
	if p := a.progressOf(item); p.Pct != 100 {
		t.Fatalf("进度没涨 %+v", p)
	}
}

func TestProgressUsesBestAttachment(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	item := f.item["ITEMAAAA"]
	a.progressRecord("ATTAAAAA", store.ReadKindPDF, 10, 100)
	progressAttachment(t, a, item, "ATTEPUB01", "application/epub+zip")
	a.progressRecord("ATTEPUB01", store.ReadKindFlow, 800, 1000)
	a.loadProgress(a.items)
	if p := a.progressOf(item); p.Pct != 80 || p.Kind != store.ReadKindFlow {
		t.Fatalf("取到的不是最大进度 %+v", p)
	}
}

func TestProgressFromPDFReader(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	item := f.item["ITEMAAAA"]
	r := &nativeReader{pages: 412, opts: nativeOptions{Key: "ATTAAAAA", App: a}}
	r.progressSaved(savedView{PageIndex: 30})
	p := a.progressOf(item)
	if p.Pct != 8 || p.Pos != 31 || p.Total != 412 || p.Kind != store.ReadKindPDF {
		t.Fatalf("pdf progress %+v", p)
	}
	r.progressSaved(savedView{PageIndex: 411})
	if p := a.progressOf(item); p.Pct != 100 || p.Pos != 412 {
		t.Fatalf("pdf end %+v", p)
	}
	r.progressSaved(savedView{PageIndex: 3})
	if p := a.progressOf(item); p.Pct != 100 || p.Pos != 412 {
		t.Fatalf("pdf went back %+v", p)
	}
}

func TestProgressFromEPUBReader(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	item := f.item["ITEMAAAA"]
	progressAttachment(t, a, item, "ATTEPUB01", "application/epub+zip")
	blocks := make([]flowdoc.Block, 100)
	r := &flowReader{
		kind:        flowEPUB,
		key:         "ATTEPUB01",
		opts:        flowOptions{App: a},
		spine:       []int{0, 1, 2},
		cur:         1,
		chapterLens: []int{100, 100, 100},
		totalLen:    300,
		lensReady:   true,
		docs: map[int]*flowChapter{
			0: {doc: &flowdoc.Doc{Blocks: blocks}},
			1: {doc: &flowdoc.Doc{Blocks: blocks}},
			2: {doc: &flowdoc.Doc{Blocks: blocks}},
		},
	}
	r.progressSaved(&flowPos{Chapter: 1, Block: 49})
	p := a.progressOf(item)
	if p.Pct != 50 || p.Kind != store.ReadKindFlow {
		t.Fatalf("epub progress %+v", p)
	}
	r.progressSaved(&flowPos{Chapter: 0, Block: 0})
	if p := a.progressOf(item); p.Pct != 50 {
		t.Fatalf("epub went back %+v", p)
	}
	r.progressSaved(&flowPos{Chapter: 2, Block: 99})
	if p := a.progressOf(item); p.Pct != 100 {
		t.Fatalf("epub end %+v", p)
	}
}

func TestProgressFromSnapshotReader(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	item := f.item["ITEMAAAA"]
	progressAttachment(t, a, item, "ATTSNAP01", "text/html")
	ch := &flowChapter{doc: &flowdoc.Doc{Blocks: make([]flowdoc.Block, 10)}}
	r := &flowReader{
		kind: flowSnapshot,
		key:  "ATTSNAP01",
		opts: flowOptions{App: a},
		snap: ch,
		docs: map[int]*flowChapter{0: ch},
	}
	r.progressSaved(&flowPos{Block: 4})
	p := a.progressOf(item)
	if p.Pct != 50 || p.Kind != store.ReadKindFlow {
		t.Fatalf("snapshot progress %+v", p)
	}
	r.progressSaved(&flowPos{Block: 0})
	if p := a.progressOf(item); p.Pct != 50 {
		t.Fatalf("snapshot went back %+v", p)
	}
}

func TestProgressSortsRows(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	low := f.item["ITEMBBBB"]
	high := f.item["ITEMCCCC"]
	a.sort, a.desc = progressKind, false
	progressAttachment(t, a, low, "ATTLOW001", "application/pdf")
	progressAttachment(t, a, high, "ATTHIGH01", "application/pdf")
	a.progressRecord("ATTLOW001", store.ReadKindPDF, 20, 100)
	a.progressRecord("ATTHIGH01", store.ReadKindPDF, 80, 100)
	a.loadProgress(a.items)
	a.sortRows(a.all)
	var order []int64
	for _, r := range a.all {
		order = append(order, r.ID)
	}
	if len(order) < 4 || order[len(order)-2] != low || order[len(order)-1] != high {
		t.Fatalf("排序不对 %v", order)
	}
	for _, id := range order[:len(order)-2] {
		if id == low || id == high {
			t.Fatalf("有进度的条目排到了前面 %v", order)
		}
	}
	a.desc = true
	a.sortRows(a.all)
	if a.all[0].ID != high || a.all[1].ID != low {
		t.Fatalf("倒序不对 %v", order)
	}
}

func TestProgressMenuMarksDoneAndClears(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	first := f.item["ITEMAAAA"]
	second := f.item["ITEMBBBB"]
	secondAtt := progressAttachment(t, a, second, "ATTBBBBB", "application/pdf")
	a.progressRecord("ATTAAAAA", store.ReadKindPDF, 40, 100)
	a.progressRecord("ATTBBBBB", store.ReadKindPDF, 10, 100)
	a.reload()

	f.tt.Frame()
	f.click("Arco de la niebla")
	f.clickWith(ui.Shift, "Bajo la niebla")
	if a.lib.chosen.Len() < 2 {
		t.Fatalf("多选失败 %d", a.lib.chosen.Len())
	}
	f.rightClick("Bajo la niebla")
	if err := f.tt.ChooseMenuItem("阅读进度", "标为已读完"); err != nil {
		t.Fatalf("%v %v", err, f.tt.Texts())
	}
	a.settle()
	f.tt.Frame()
	for _, id := range []int64{first, second} {
		if p := a.progressOf(id); p.Pct != 100 {
			t.Fatalf("item %d 没标成读完 %+v", id, p)
		}
	}
	if p, ok := a.st.ReadProgressItem(secondAtt); !ok || p.Pct != 100 {
		t.Fatalf("store %+v", p)
	}

	f.rightClick("Bajo la niebla")
	if err := f.tt.ChooseMenuItem("阅读进度", "清除阅读进度"); err != nil {
		t.Fatalf("%v %v", err, f.tt.Texts())
	}
	a.settle()
	f.tt.Frame()
	for _, id := range []int64{first, second} {
		if p := a.progressOf(id); p.Pct != 0 {
			t.Fatalf("item %d 进度没清掉 %+v", id, p)
		}
	}
}

func TestProgressBackfillFromViewState(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	att := f.item["ATTAAAAA"]
	if err := a.st.Exec(`INSERT INTO view_state(item, state) VALUES(?,'{"pageIndex":41,"scale":1,"rotation":0}')`, att); err != nil {
		t.Fatal(err)
	}
	if err := a.st.Exec(`INSERT INTO fulltext_doc(item, version, total_pages) VALUES(?,1,412)`, att); err != nil {
		t.Fatal(err)
	}
	a.prog = progressState{}
	a.backfillProgress()
	p, ok := a.st.ReadProgressItem(att)
	if !ok || p.Pos != 42 || p.Total != 412 || p.Pct != 10 {
		t.Fatalf("回填 %+v", p)
	}
	if a.st.Pref(prefProgressSeed, "") != "true" {
		t.Fatal("回填标记没存")
	}

	other := f.item["ITEMBBBB"]
	a2 := progressAttachment(t, a, other, "ATTBBBBB", "application/pdf")
	if err := a.st.Exec(`INSERT INTO view_state(item, state) VALUES(?,'{"pageIndex":3}')`, a2); err != nil {
		t.Fatal(err)
	}
	a.backfillProgress()
	if _, ok := a.st.ReadProgressItem(a2); ok {
		t.Fatal("没有总页数也回填了")
	}
}

func TestProgressTitleLineSetting(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	if a.progressTitleEnabled() {
		t.Fatal("标题细线默认该是关的")
	}
	a.openPluginPage(builtinPluginKey("heat"))
	tt := ui.NewTester(a.settingsView, 760, 1500)
	tt.Frame()
	if err := tt.Click("在标题下方显示阅读进度"); err != nil {
		t.Fatalf("%v %v", err, tt.Texts())
	}
	if !a.progressTitleEnabled() {
		t.Fatal("开关没生效")
	}
	if got := a.st.Pref(prefProgressTitle, ""); got != "true" {
		t.Fatalf("pref %q", got)
	}
}

func TestProgressListRenders(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	a.progressRecord("ATTAAAAA", store.ReadKindPDF, 31, 412)
	high := f.item["ITEMBBBB"]
	progressAttachment(t, a, high, "ATTHIGH01", "application/pdf")
	a.progressRecord("ATTHIGH01", store.ReadKindFlow, 1000, 1000)
	a.reload()
	f.tt.Frame()
	if !f.tt.HasText("阅读进度") {
		t.Fatalf("表头没有阅读进度 %v", f.tt.Texts())
	}
	if !f.tt.HasText("8%") {
		t.Fatalf("没画出百分比 %v", f.tt.Texts())
	}
	if !f.tt.HasText("100%") {
		t.Fatalf("没画出读完的百分比 %v", f.tt.Texts())
	}
}

func TestFlowStateCarriesProgressPct(t *testing.T) {
	store := newFlowTestStore()
	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "Uno", body: "<p>Primera parte.</p>"},
		{title: "Dos", body: "<p>Segunda parte.</p>"},
	})
	r := flowReaderOpts(t, data, "application/epub+zip", store, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 8)
	r.applyPos(flowPos{Chapter: 1, Block: 0})
	r.saveState()
	raw, err := store.annots.ViewState(context.Background(), "ATTFLOW1")
	if err != nil || len(raw) == 0 {
		t.Fatalf("state = %q %v", raw, err)
	}
	var st flowState
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if st.Pct <= 0 || st.Pct >= 100 {
		t.Fatalf("saved pct = %d", st.Pct)
	}
}
