package app

import (
	"context"
	"slices"
	"testing"

	"gotero/internal/store"
	"gotero/internal/sync"
)

func seedPublicationColumnFixture(t *testing.T, cols map[string]bool) (*libFixture, map[string]int64) {
	t.Helper()
	f := newLibFixture(t)
	a := f.a
	a.layout.item = false
	ctx := context.Background()
	for _, id := range f.item {
		if err := a.st.TrashItems([]int64{id}); err != nil {
			t.Fatal(err)
		}
	}
	items := []map[string]any{
		{"key": "COLJRNL1", "itemType": "journalArticle", "title": "Journal Paper", "date": "2026", "publicationTitle": "ACM Transactions on Graphics"},
		{"key": "COLCONF1", "itemType": "conferencePaper", "title": "CVPR Paper", "date": "2024", "proceedingsTitle": "IEEE/CVF CVPR 2024", "conferenceName": "CVPR"},
		{"key": "COLCONF2", "itemType": "conferencePaper", "title": "NeurIPS Paper", "date": "2024", "conferenceName": "NeurIPS 2024"},
		{"key": "COLTHES1", "itemType": "thesis", "title": "PhD Thesis", "date": "2025", "university": "清华大学"},
		{"key": "COLBKSC1", "itemType": "bookSection", "title": "Book Chapter", "date": "2023", "bookTitle": "Deep Learning Foundations"},
		{"key": "COLPREP1", "itemType": "preprint", "title": "Preprint Paper", "date": "2025", "repository": "arXiv"},
		{"key": "COLWEBP1", "itemType": "webpage", "title": "Web Article", "date": "2025", "websiteTitle": "Gotero Documentation"},
		{"key": "COLREPT1", "itemType": "report", "title": "Tech Report", "date": "2025", "institution": "OpenAI"},
		{"key": "COLPRES1", "itemType": "presentation", "title": "Talk Slides", "date": "2025", "meetingName": "GopherCon 2025"},
		{"key": "COLEMPT1", "itemType": "journalArticle", "title": "No Venue Journal", "date": "2024", "publisher": "ShouldNotShowAsPublication"},
	}
	for _, d := range items {
		if err := a.st.PutObject(ctx, testLib, sync.TypeItem, &sync.Object{Key: d["key"].(string), Version: 1, Synced: true, Data: d}); err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]int64{}
	r, err := a.st.Query(`SELECT id, key FROM items WHERE deleted=0 AND listable=1`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		ids[r.Str("key")] = r.Int("id")
	}
	a.colOn = cols
	a.saveColumns()
	a.tblCols = a.visibleColumns()
	a.invalidateLibCache()
	a.reload()
	a.columnsChanged()
	a.refreshMain()
	f.tt.Frame()
	return f, ids
}

func TestPublicationColumnRendersNonJournalItemTypes(t *testing.T) {
	f, _ := seedPublicationColumnFixture(t, map[string]bool{
		"title":            true,
		"publicationTitle": true,
	})
	wantVisible := []string{
		"ACM Transactions on Graphics",
		"IEEE/CVF CVPR 2024",
		"NeurIPS 2024",
		"清华大学",
		"Deep Learning Foundations",
		"arXiv",
		"Gotero Documentation",
		"OpenAI",
		"GopherCon 2025",
	}
	for _, text := range wantVisible {
		if _, ok := f.tt.Find(text); !ok {
			t.Errorf("publicationTitle column missing rendered text %q", text)
		}
	}
	if _, ok := f.tt.Find("ShouldNotShowAsPublication"); ok {
		t.Errorf("journalArticle without publicationTitle should not display publisher in publicationTitle column")
	}
}

func TestPublisherColumnRendersMappedFields(t *testing.T) {
	f, _ := seedPublicationColumnFixture(t, map[string]bool{
		"title":     true,
		"publisher": true,
	})
	for _, text := range []string{"清华大学", "arXiv", "OpenAI", "ShouldNotShowAsPublication"} {
		if _, ok := f.tt.Find(text); !ok {
			t.Errorf("publisher column missing rendered text %q", text)
		}
	}
}

func TestPublicationColumnSortMatchesReloadAcrossItemTypes(t *testing.T) {
	f, ids := seedPublicationColumnFixture(t, map[string]bool{
		"title":            true,
		"publicationTitle": true,
		"publisher":        true,
	})
	a := f.a
	keyByID := make(map[int64]string, len(ids))
	for k, id := range ids {
		keyByID[id] = k
	}

	for _, col := range []string{"publicationTitle", "publisher"} {
		for pass := 0; pass < 2; pass++ {
			a.setSortColumn(col)
			got := itemIDsOf(a.sig().items.Peek())
			a.reload()
			want := itemIDsOf(a.sig().items.Peek())
			if !slices.Equal(got, want) {
				t.Fatalf("col=%s desc=%v in-memory vs reload mismatch:\n got=%v\nwant=%v", col, a.desc, got, want)
			}
		}
	}

	a.setSortColumn("publicationTitle")
	if a.desc {
		a.setSortColumn("publicationTitle")
	}
	gotKeys := make([]string, 0, len(ids))
	for _, row := range a.sig().items.Peek() {
		gotKeys = append(gotKeys, keyByID[row.ID])
	}
	if gotKeys[len(gotKeys)-1] != "COLEMPT1" {
		t.Fatalf("empty publication item should sort last in asc order, got %v", gotKeys)
	}
	wantNonEmpty := []string{
		"COLJRNL1",
		"COLPREP1",
		"COLBKSC1",
		"COLPRES1",
		"COLWEBP1",
		"COLCONF1",
		"COLCONF2",
		"COLREPT1",
		"COLTHES1",
	}
	if !slices.Equal(gotKeys[:len(wantNonEmpty)], wantNonEmpty) {
		t.Fatalf("publicationTitle asc order = %v, want %v", gotKeys[:len(wantNonEmpty)], wantNonEmpty)
	}

	a.toggleColumn("publicationTitle")
	a.setSortColumn("publicationTitle")
	gotHidden := itemIDsOf(a.sig().items.Peek())
	sqlRows, err := a.st.ListItems(store.CollAll, "publicationTitle", a.desc, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gotHidden, itemIDsOf(sqlRows)) {
		t.Fatalf("hidden publicationTitle sort mismatch:\n got=%v\nwant=%v", gotHidden, itemIDsOf(sqlRows))
	}
}

func TestDetailVenueIncludesThesisAndPreprint(t *testing.T) {
	f, ids := seedPublicationColumnFixture(t, map[string]bool{"title": true})
	cases := []struct {
		key  string
		want string
	}{
		{"COLJRNL1", "ACM Transactions on Graphics"},
		{"COLCONF1", "IEEE/CVF CVPR 2024"},
		{"COLCONF2", "NeurIPS 2024"},
		{"COLTHES1", "清华大学"},
		{"COLPREP1", "arXiv"},
		{"COLREPT1", "OpenAI"},
		{"COLPRES1", "GopherCon 2025"},
	}
	for _, tc := range cases {
		d, err := f.a.st.Detail(ids[tc.key])
		if err != nil {
			t.Fatal(err)
		}
		if got := detailVenue(d); got != tc.want {
			t.Errorf("detailVenue(%s) = %q, want %q", tc.key, got, tc.want)
		}
	}
}
