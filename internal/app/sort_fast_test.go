package app

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"strconv"
	"testing"

	"gotero/internal/store"
	"gotero/internal/sync"
)

func seedSortFixture(t *testing.T) *App {
	t.Helper()
	a, _ := freshApp(t)
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	items := []map[string]any{
		{"key": "SRT00001", "itemType": "journalArticle", "title": "Transformer Study 10", "date": "2020", "publicationTitle": "Nature", "creators": []any{map[string]any{"creatorType": "author", "firstName": "A", "lastName": "García"}}, "dateAdded": "2026-01-02 10:00:00", "dateModified": "2026-01-05 10:00:00"},
		{"key": "SRT00002", "itemType": "journalArticle", "title": "Transformer Study 2", "date": "2020", "publicationTitle": "Nature", "creators": []any{map[string]any{"creatorType": "author", "firstName": "A", "lastName": "García"}}, "dateAdded": "2026-01-01 10:00:00", "dateModified": "2026-01-06 10:00:00"},
		{"key": "SRT00003", "itemType": "book", "title": "深度学习与医学影像", "date": "2019", "publicationTitle": "", "creators": []any{map[string]any{"creatorType": "author", "firstName": "三", "lastName": "张"}}, "dateAdded": "2026-01-03 10:00:00", "dateModified": "2026-01-03 10:00:00"},
		{"key": "SRT00004", "itemType": "conferencePaper", "title": "图神经网络综述", "date": "2022", "publicationTitle": "CVPR", "creators": []any{map[string]any{"creatorType": "author", "firstName": "四", "lastName": "李"}}, "dateAdded": "2026-01-04 10:00:00", "dateModified": "2026-01-04 10:00:00"},
		{"key": "SRT00005", "itemType": "journalArticle", "title": "乡村治理研究", "date": "", "publicationTitle": "社会学研究", "creators": []any{map[string]any{"creatorType": "author", "firstName": "五", "lastName": "王"}}, "dateAdded": "2026-01-05 10:00:00", "dateModified": "2026-01-01 10:00:00"},
		{"key": "SRT00006", "itemType": "book", "title": "", "date": "2018", "publicationTitle": "MIT Press", "creators": []any{map[string]any{"creatorType": "author", "firstName": "B", "lastName": "Müller"}}, "dateAdded": "2026-01-06 10:00:00", "dateModified": "2026-01-02 10:00:00"},
		{"key": "SRT00007", "itemType": "journalArticle", "title": "alpha-beta", "date": "2021", "publicationTitle": "Science", "creators": []any{}, "dateAdded": "2026-01-07 10:00:00", "dateModified": "2026-01-07 10:00:00"},
		{"key": "SRT00008", "itemType": "journalArticle", "title": "alphabeta", "date": "2021", "publicationTitle": "Science", "creators": []any{map[string]any{"creatorType": "author", "firstName": "A", "lastName": "Chen"}}, "dateAdded": "2026-01-08 10:00:00", "dateModified": "2026-01-08 10:00:00"},
		{"key": "SRT00009", "itemType": "journalArticle", "title": "AlphaBeta", "date": "2021", "publicationTitle": "Cell", "creators": []any{map[string]any{"creatorType": "author", "firstName": "A", "lastName": "chen"}}, "dateAdded": "2026-01-09 10:00:00", "dateModified": "2026-01-09 10:00:00"},
		{"key": "SRT00010", "itemType": "report", "title": "白皮书 2024", "date": "2024-05-01", "publicationTitle": "", "creators": []any{map[string]any{"creatorType": "author", "firstName": "一", "lastName": "陈"}}, "dateAdded": "2026-01-10 10:00:00", "dateModified": "2026-01-10 10:00:00"},
	}
	for _, d := range items {
		k := d["key"].(string)
		if err := a.st.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{Key: k, Version: 1, Synced: true, Data: d}); err != nil {
			t.Fatal(err)
		}
	}
	a.colOn = map[string]bool{
		"title": true, "creators": true, "date": true, "type": true,
		"year": true, "publicationTitle": true, "dateAdded": true, "dateModified": true,
	}
	a.saveColumns()
	a.load()
	return a
}

func itemIDsOf(rows []store.Row) []int64 {
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func TestSetSortColumnMatchesFullReload(t *testing.T) {
	a := seedSortFixture(t)
	cols := []string{"title", "creators", "date", "type", "year", "publicationTitle", "dateAdded", "dateModified"}
	for _, col := range cols {
		for pass := 0; pass < 2; pass++ {
			a.setSortColumn(col)
			got := itemIDsOf(a.sig().items.Peek())
			a.reload()
			want := itemIDsOf(a.sig().items.Peek())
			if !slices.Equal(got, want) {
				t.Fatalf("col=%s desc=%v mismatch:\n got=%v\nwant=%v", col, a.desc, got, want)
			}
		}
	}
}

func TestSetSubSortMatchesFullReload(t *testing.T) {
	a := seedSortFixture(t)
	a.setSortColumn("date")
	for _, sub := range []string{"title", "creators", "year", ""} {
		a.setSubSort(sub)
		got := itemIDsOf(a.sig().items.Peek())
		a.reload()
		want := itemIDsOf(a.sig().items.Peek())
		if !slices.Equal(got, want) {
			t.Fatalf("primary=%s sub=%s mismatch:\n got=%v\nwant=%v", a.sort, sub, got, want)
		}
	}
}

func TestSetSortColumnPreservesSelectionAndFilter(t *testing.T) {
	a := seedSortFixture(t)
	a.setQuickText("alpha")
	a.runFilter()
	before := a.sig().items.Peek()
	if len(before) != 3 {
		t.Fatalf("expected 3 filtered items, got %d", len(before))
	}
	keep := before[1].ID
	a.selectItem(1)
	a.setSortColumn("date")
	after := a.sig().items.Peek()
	if len(after) != 3 {
		t.Fatalf("expected 3 filtered items after sort, got %d", len(after))
	}
	if a.sig().selID.Peek() != keep {
		t.Fatalf("expected selection %d preserved, got %d", keep, a.sig().selID.Peek())
	}
}

func seedHiddenSortFixture(t *testing.T) *App {
	t.Helper()
	a, _ := freshApp(t)
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	items := []map[string]any{
		{"key": "HDN00001", "itemType": "journalArticle", "title": "Zebra", "date": "2020", "publicationTitle": "Nature", "publisher": "Springer", "language": "zh-CN", "DOI": "10.1000/z", "volume": "10", "citationKey": "zkey"},
		{"key": "HDN00002", "itemType": "journalArticle", "title": "alpha", "date": "2019", "publicationTitle": "Cell", "publisher": "MIT Press", "language": "en", "DOI": "10.1000/a", "volume": "2", "citationKey": "akey"},
		{"key": "HDN00003", "itemType": "journalArticle", "title": "Alpha", "date": "", "publicationTitle": "Science", "publisher": "Elsevier", "language": "de", "DOI": "10.1000/m", "volume": "1", "citationKey": "mkey"},
		{"key": "HDN00004", "itemType": "journalArticle", "title": "", "date": "2021", "publicationTitle": "", "publisher": "", "language": "", "DOI": "", "volume": "", "citationKey": ""},
		{"key": "HDN00005", "itemType": "journalArticle", "title": "Beta", "date": "2020", "publicationTitle": "Nature", "publisher": "MIT Press", "language": "en", "DOI": "10.1000/b", "volume": "3", "citationKey": "bkey"},
		{"key": "HDN00006", "itemType": "journalArticle", "title": "beta", "date": "2018", "publicationTitle": "Science", "publisher": "AAAS", "language": "fr", "DOI": "10.1000/c", "volume": "12", "citationKey": "ckey"},
	}
	for i, d := range items {
		d["dateAdded"] = fmt.Sprintf("2026-01-%02d 09:00:00", i+1)
		d["dateModified"] = fmt.Sprintf("2026-01-%02d 10:00:00", 10-i)
		d["creators"] = []any{map[string]any{"creatorType": "author", "firstName": "A", "lastName": []string{"Wang", "Chen", "Smith", "García", "Chen", "Zhang"}[i]}}
		if err := a.st.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{Key: d["key"].(string), Version: 1, Synced: true, Data: d}); err != nil {
			t.Fatal(err)
		}
	}
	a.colOn = map[string]bool{"title": true, "creators": true, "date": true}
	a.saveColumns()
	a.load()
	return a
}

func TestHiddenColumnSortPreservesSQLOrder(t *testing.T) {
	a := seedHiddenSortFixture(t)
	hiddenCols := []string{"publicationTitle", "publisher", "language", "DOI", "volume", "citationKey"}
	for _, col := range hiddenCols {
		for pass := 0; pass < 2; pass++ {
			a.setSortColumn(col)
			got := itemIDsOf(a.sig().items.Peek())
			sqlRows, err := a.st.ListItems(store.CollAll, col, a.desc, 0)
			if err != nil {
				t.Fatal(err)
			}
			want := itemIDsOf(sqlRows)
			if !slices.Equal(got, want) {
				t.Fatalf("hidden col=%s desc=%v:\n got=%v\nwant=%v", col, a.desc, got, want)
			}
			for _, sub := range []string{"title", "date", "creators"} {
				a.setSubSort(sub)
				gotSub := itemIDsOf(a.sig().items.Peek())
				ref, err := a.st.ListItems(store.CollAll, col, a.desc, 0)
				if err != nil {
					t.Fatal(err)
				}
				a.sortRowsDirect(ref, col, sub, a.desc)
				wantSub := itemIDsOf(ref)
				if !slices.Equal(gotSub, wantSub) {
					t.Fatalf("hidden col=%s desc=%v sub=%s:\n got=%v\nwant=%v", col, a.desc, sub, gotSub, wantSub)
				}
			}
			a.setSubSort("")
		}
	}
}

func TestHideSortedColumnReloadAndRestart(t *testing.T) {
	a := seedHiddenSortFixture(t)
	for _, col := range []string{"publicationTitle", "publisher", "language", "volume", "citationKey"} {
		a.toggleColumn(col)
		a.setSortColumn(col)
		a.toggleColumn(col)
		a.reload()
		got := itemIDsOf(a.sig().items.Peek())
		sqlRows, err := a.st.ListItems(store.CollAll, col, a.desc, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := itemIDsOf(sqlRows)
		if !slices.Equal(got, want) {
			t.Fatalf("hide+reload col=%s desc=%v:\n got=%v\nwant=%v", col, a.desc, got, want)
		}
	}

	a.toggleColumn("publisher")
	a.setSortColumn("publisher")
	a.setSortColumn("publisher")
	wantVisible := itemIDsOf(a.sig().items.Peek())
	restarted := &App{dir: a.dir, st: a.st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: a.plugins}
	restarted.sig().nav.Set("lib")
	restarted.load()
	if restarted.sort != "publisher" || !restarted.desc {
		t.Fatalf("restart sort = (%s, %v), want (publisher, true)", restarted.sort, restarted.desc)
	}
	if got := itemIDsOf(restarted.sig().items.Peek()); !slices.Equal(got, wantVisible) {
		t.Fatalf("restart visible sort mismatch:\n got=%v\nwant=%v", got, wantVisible)
	}

	a.toggleColumn("publisher")
	restartedHidden := &App{dir: a.dir, st: a.st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: a.plugins}
	restartedHidden.sig().nav.Set("lib")
	restartedHidden.load()
	if restartedHidden.sort != "title" || restartedHidden.desc {
		t.Fatalf("restart after hiding sorted col = (%s, %v), want (title, false)", restartedHidden.sort, restartedHidden.desc)
	}
	restartedHidden.reload()
	if got := itemIDsOf(restartedHidden.sig().items.Peek()); len(got) != 6 {
		t.Fatalf("restart after hide rows = %d, want 6", len(got))
	}
}

func BenchmarkSortRows10k(b *testing.B) {
	r := rand.New(rand.NewSource(7))
	lasts := []string{"Smith", "García", "Müller", "Chen", "Wang", "Johnson", "Kim", "张", "李", "王", "陈", "刘"}
	methods := []string{"Transformer", "Diffusion Model", "深度学习", "图神经网络", "扎根理论"}
	rows := make([]store.Row, 10000)
	for i := range rows {
		rows[i] = store.Row{
			ID:       int64(i + 1),
			Type:     "journalArticle",
			Title:    fmt.Sprintf("%s Study %d", methods[r.Intn(len(methods))], i+1),
			Creators: fmt.Sprintf("%s, %c.", lasts[r.Intn(len(lasts))], 'A'+r.Intn(26)),
			Date:     strconv.Itoa(1990 + r.Intn(36)),
		}
	}
	a := &App{sort: "title", colOn: map[string]bool{"title": true, "creators": true, "date": true}}
	a.all = rows
	cols := []string{"title", "creators", "date"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := cols[i%len(cols)]
		a.sort = c
		a.desc = (i/len(cols))%2 == 1
		a.sortRowsInMemory(a.all)
	}
}
