//go:build mygo_v0_pending

package app

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/jrank"
	"gotero/internal/store"
)

type rankStubCache struct {
	rows []store.JournalRankRow
}

func (c *rankStubCache) LoadJournalRanks() ([]store.JournalRankRow, error) { return c.rows, nil }
func (c *rankStubCache) SaveJournalRank(store.JournalRankRow) error        { return nil }

type freeStub struct{}

func (freeStub) Lookup(context.Context, string, string) (jrank.Free, bool, error) {
	return jrank.Free{}, false, nil
}

type rankStubLookup struct{}

func (rankStubLookup) Lookup(context.Context, string, string) (jrank.Rank, bool, error) {
	return jrank.Rank{}, false, nil
}
func (rankStubLookup) Verify(context.Context, string) error { return nil }

func rankRow(name, data string) store.JournalRankRow {
	now := strconv.FormatInt(time.Now().Unix(), 10)
	return store.JournalRankRow{Key: jrank.Key(name, ""), Name: name, Found: true,
		Fetched: time.Now().Unix(), Data: `{"ra":` + now + `,"rk":true,"r":` + data + `}`}
}

func newRankApp(t *testing.T, rows []store.JournalRankRow) *App {
	t.Helper()
	a := layoutApp(t)
	a.jrank = jrank.NewService(&rankStubCache{rows: rows}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.jrank.SetKey("stub")
	a.rowExtra = map[int64]store.RowExtra{}
	return a
}

func addJournal(t *testing.T, a *App, title, venue string) int64 {
	t.Helper()
	id, err := a.st.CreateItem("journalArticle", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetField(id, "title", title); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetField(id, "publicationTitle", venue); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestJRankExtraColumnsExistAndStayHidden(t *testing.T) {
	for _, id := range []string{"casRank", "jcrRank"} {
		c, ok := columnByID(id)
		if !ok {
			t.Fatalf("%s is missing", id)
		}
		if !c.Sortable || !isJRankKind(c.Kind) || !jrankSortKey(id) {
			t.Fatalf("%s: %+v", id, c)
		}
		for _, d := range defaultColumnIDs {
			if d == id {
				t.Fatalf("%s must be off by default", id)
			}
		}
	}
}

func TestJRankSortsByCASAndJCR(t *testing.T) {
	a := newRankApp(t, []store.JournalRankRow{
		rankRow("Top", `{"o":{"sciUp":"医学1区","sciUpTop":"医学TOP","sci":"Q1"}}`),
		rankRow("Mid", `{"o":{"sciUp":"医学2区","sci":"Q2"}}`),
		rankRow("Low", `{"o":{"sciUp":"医学4区","sci":"Q4"}}`),
	})
	list := []store.Row{}
	for i, name := range []string{"Low", "None", "Top", "Mid"} {
		id := int64(i + 1)
		list = append(list, store.Row{ID: id, Type: "journalArticle", Title: name})
		a.rowExtra[id] = store.RowExtra{Fields: map[string]string{"publicationTitle": name}}
	}
	a.rowExtra[2] = store.RowExtra{}
	order := func(rows []store.Row) string {
		out := ""
		for _, r := range rows {
			out += r.Title + " "
		}
		return out
	}
	for _, key := range []string{"casRank", "jcrRank"} {
		a.sort, a.desc = key, false
		got := append([]store.Row(nil), list...)
		a.sortRows(got)
		if order(got) != "Top Mid Low None " {
			t.Fatalf("%s asc = %s", key, order(got))
		}
		a.desc = true
		got = append([]store.Row(nil), list...)
		a.sortRows(got)
		if order(got) != "Low Mid Top None " {
			t.Fatalf("%s desc = %s", key, order(got))
		}
	}
}

func TestJRankCellShowsFreeSourceWithoutKey(t *testing.T) {
	a := layoutApp(t)
	now := strconv.FormatInt(time.Now().Unix(), 10)
	a.jrank = jrank.NewService(&rankStubCache{rows: []store.JournalRankRow{
		{Key: jrank.Key("Revista de Filología Española", ""), Name: "Revista de Filología Española",
			Fetched: time.Now().Unix(), Data: `{"fa":` + now + `,"fk":true,"f":{"n":"Revista de Filología Española","c":0.26,"h":22,"d":true}}`},
	}}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.jrank.SetFreeClient(freeStub{})
	a.rowExtra = map[int64]store.RowExtra{1: {Fields: map[string]string{"publicationTitle": "Revista de Filología Española"}}}
	e := a.jrank.GetISSN("Revista de Filología Española", "", false)
	if e.FreeStatus != jrank.Found || jrank.FreeShort(e.Free) != "被引 0.26 · DOAJ" {
		t.Fatalf("entry = %+v", e)
	}
	row := store.Row{ID: 1, Type: "journalArticle", Title: "Un poema"}
	if got := a.jrankSortValue(row, jrankKindRank); got == "" {
		t.Fatal("free data should make the row sortable in the rank column")
	}
}

func TestJRankWritesExtraInGreenFrogFormat(t *testing.T) {
	a := newRankApp(t, []store.JournalRankRow{
		rankRow("外国文学研究", `{"o":{"ahci":"是","cssci":"CSSCI","pku":"1","ami":"一类"}}`),
	})
	id := addJournal(t, a, "一篇论文", "外国文学研究")
	if err := a.st.SetField(id, "extra", "citation-key: perez2020"); err != nil {
		t.Fatal(err)
	}
	if n := a.jrankWriteExtraFor([]int64{id}); n != 1 {
		t.Fatalf("written = %d", n)
	}
	d, err := a.st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	extra := fieldValue(d.Fields, "extra")
	for _, want := range []string{"EI: 否", "中文核心期刊/北大核心: 是", "CSSCI/南大核心: 是", "A&HCI: 是", "AMI: 一类", "citation-key: perez2020"} {
		if !strings.Contains(extra, want) {
			t.Fatalf("extra missing %q:\n%s", want, extra)
		}
	}
	if strings.Contains(extra, "影响因子") {
		t.Fatalf("chinese items should not get an english block:\n%s", extra)
	}
}

func TestJRankWritesNothingWithoutData(t *testing.T) {
	a := newRankApp(t, nil)
	id := addJournal(t, a, "Sin datos", "Revista Desconocida")
	if n := a.jrankWriteExtraFor([]int64{id}); n != 0 {
		t.Fatalf("written = %d", n)
	}
}

func TestJRankVenueOfConferenceUsesProceedings(t *testing.T) {
	fields := map[string]string{"proceedingsTitle": "NeurIPS", "ISSN": "1234-5678"}
	v := (&App{}).jrankVenueOf("conferencePaper", fields)
	if v.Name != "NeurIPS" || v.ISSN != "1234-5678" {
		t.Fatalf("venue = %+v", v)
	}
}

func TestJRankFieldPrefFiltersListLabels(t *testing.T) {
	a := layoutApp(t)
	if err := a.st.SetPref(prefJRankFields, "cssci,pku"); err != nil {
		t.Fatal(err)
	}
	a.jrankSel = nil
	sel := a.jrankSelection()
	if !sel.On("pku") || sel.On("sciif") {
		t.Fatalf("selection = %v", sel)
	}
	if err := a.st.SetPref(prefJRankFields, ""); err != nil {
		t.Fatal(err)
	}
	a.jrankSel = nil
	sel = a.jrankSelection()
	if !sel.On("ahci") || !sel.On("cssci") || !sel.On("pku") || !sel.On("ami") {
		t.Fatalf("defaults = %v", sel)
	}
}

func TestJRankAutoLookupRespectsPref(t *testing.T) {
	a := newRankApp(t, nil)
	if err := a.st.SetPref(prefJRankAuto, "0"); err != nil {
		t.Fatal(err)
	}
	rows := []store.Row{{ID: 1, Type: "journalArticle", Title: "x"}}
	a.rowExtra[1] = store.RowExtra{Fields: map[string]string{"publicationTitle": "Nature"}}
	a.jrankAutoLookup(rows)
	if p := a.jrank.Batch(); p.Total != 0 {
		t.Fatalf("free lookups should not start a batch: %+v", p)
	}
}

func TestJRankWritesEnglishBlockForLatinJournals(t *testing.T) {
	a := newRankApp(t, []store.JournalRankRow{
		rankRow("Bulletin of Hispanic Studies", `{"o":{"sciif":"1.2","sciif5":"1.4","sci":"Q2","sciUp":"人文科学3区","eii":"EI"}}`),
	})
	id := addJournal(t, a, "A note", "Bulletin of Hispanic Studies")
	if n := a.jrankWriteExtraFor([]int64{id}); n != 1 {
		t.Fatalf("written = %d", n)
	}
	d, err := a.st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	extra := fieldValue(d.Fields, "extra")
	head := strings.Split(extra, "\n")
	want := []string{"JCR分区: Q2", "中科院分区升级版: 人文科学3区", "中科院分区基础版: 未知", "影响因子: 1.2", "5年影响因子: 1.4", "EI: 是"}
	if len(head) < len(want) {
		t.Fatalf("extra = %q", extra)
	}
	for i, w := range want {
		if head[i] != w {
			t.Fatalf("line %d = %q, want %q", i, head[i], w)
		}
	}
}

func TestJRankReadyWithoutKey(t *testing.T) {
	a := layoutApp(t)
	a.jrank = jrank.NewService(&rankStubCache{}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	if err := a.st.SetPref(prefJRankFree, "1"); err != nil {
		t.Fatal(err)
	}
	if a.jrankReady() {
		t.Fatal("ready needs a data source")
	}
	a.jrank.SetFreeClient(freeStub{})
	if !a.jrankReady() {
		t.Fatal("the free source should work without a key")
	}
	if !a.jrankFreeOn() {
		t.Fatal("free source should be on by default")
	}
}

func TestJRankSettingsPaneShowsFieldToggles(t *testing.T) {
	a := layoutApp(t)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Padding(20).Gap(12).Children(func() { a.settingsJournalRank(c) })
	}, 720, 900)
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"数据从哪来", "OpenAlex", "easyScholar 密钥", "列表里显示哪些", "自动", "批量更新", "A&HCI", "CSSCI", "AMI", "北大核心"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("settings pane missing %q", want)
		}
	}
}

func TestJRankSettingsTogglesPersist(t *testing.T) {
	a := layoutApp(t)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Padding(20).Gap(12).Children(func() { a.settingsJournalRank(c) })
	}, 760, 900)
	tt.Frame()
	if err := tt.Click("北大核心"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.jrankSelection().On("pku") {
		t.Fatal("unticking 北大核心 should clear the pref")
	}
	if err := tt.Click("北大核心"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.jrankSelection().On("pku") {
		t.Fatal("ticking it back should restore the pref")
	}
}

func TestJRankSettingsShowsBatchProgress(t *testing.T) {
	a := layoutApp(t)
	a.jrank = jrank.NewService(&rankStubCache{}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.jrank.SetKey("stub")
	names := []jrank.Venue{{Name: "A"}, {Name: "B"}}
	a.jrank.StartBatch(names)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && a.jrank.Batch().Total == 0 {
		time.Sleep(2 * time.Millisecond)
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Padding(20).Gap(12).Children(func() { a.settingsJournalRank(c) })
	}, 760, 900)
	tt.Frame()
	text := strings.Join(tt.Texts(), "|")
	if !strings.Contains(text, "更新") || !strings.Contains(text, "本") {
		t.Fatalf("batch progress missing: %s", text)
	}
	a.jrank.DiscardBatch()
}

func TestJRankItemMenuOffersUpdate(t *testing.T) {
	a := layoutApp(t)
	id := addJournal(t, a, "Un poema", "Revista de Filología Española")
	a.jrank = jrank.NewService(&rankStubCache{}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.jrank.SetFreeClient(freeStub{})
	a.reload()
	tt := ui.NewTester(a.view, 1100, 700)
	tt.Frame()
	if err := tt.RightClick("Un poema"); err != nil {
		t.Fatal(err)
	}
	if err := choosePopover(tt, "更新期刊分区", "更新选中的条目"); err != nil {
		t.Fatalf("%v", err)
	}
	tt.Frame()
	if p := a.jrank.Batch(); p.Total != 1 {
		t.Fatalf("batch = %+v", p)
	}
	a.jrank.DiscardBatch()
	_ = id
}
