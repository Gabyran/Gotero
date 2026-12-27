package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
	"gotero/internal/reader"
	"gotero/internal/wordint"
)

func z11CiteNewReader(pages, openPage int, labels ...string) *nativeReader {
	r := &nativeReader{
		readerPane: newReaderPane(),
		pages:      pages,
		labels:     labels,
	}
	r.openPage = openPage
	return r
}

func z11CiteSeedItemWithAttachments(t *testing.T, a *App, title string, attCount int) (int64, string, []int64, []string) {
	t.Helper()
	ctx := context.Background()
	saved, err := a.st.SaveItems(ctx, 1, []connector.ItemData{{
		ItemType: "journalArticle",
		Title:    title,
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Ashish", LastName: "Vaswani"}},
		Extra:    map[string]any{"date": "2021"},
	}})
	if err != nil {
		t.Fatalf("SaveItems parent: %v", err)
	}
	parentKey := saved[0].Key
	parentID, err := a.st.ItemIDByKey(1, parentKey)
	if err != nil || parentID == 0 {
		t.Fatalf("ItemIDByKey parent: %d %v", parentID, err)
	}
	attItems := make([]connector.ItemData, 0, attCount)
	for i := 0; i < attCount; i++ {
		attItems = append(attItems, connector.ItemData{
			ItemType:    "attachment",
			ParentItem:  parentKey,
			LinkMode:    "imported_file",
			Title:       fmt.Sprintf("Paper-%d.pdf", i+1),
			ContentType: "application/pdf",
			Filename:    fmt.Sprintf("paper-%d.pdf", i+1),
		})
	}
	savedAtts, err := a.st.SaveItems(ctx, 1, attItems)
	if err != nil {
		t.Fatalf("SaveItems atts: %v", err)
	}
	attIDs := make([]int64, 0, attCount)
	attKeys := make([]string, 0, attCount)
	for _, sa := range savedAtts {
		id, err := a.st.ItemIDByKey(1, sa.Key)
		if err != nil || id == 0 {
			t.Fatalf("ItemIDByKey att %s: %d %v", sa.Key, id, err)
		}
		attIDs = append(attIDs, id)
		attKeys = append(attKeys, sa.Key)
	}
	return parentID, parentKey, attIDs, attKeys
}

func TestZ11CiteDialogAutoSuggestsReaderPage(t *testing.T) {
	t.Run("page-label-down-enter", func(t *testing.T) {
		a := prefsTestApp(t)
		parentID, _, attIDs, attKeys := z11CiteSeedItemWithAttachments(t, a, "Attention Is All You Need", 1)
		tab := &readerTab{
			att:  attIDs[0],
			key:  attKeys[0],
			r:    z11CiteNewReader(6, 3, "i", "ii", "iii", "iv", "10", "11"),
			used: 1,
		}
		a.tabs().list = []*readerTab{tab}
		a.tabs().cur = tab

		d := newWordCiteDialog(a, nil)
		d.setRows(a.wordCiteRows([]int64{parentID}, 5))
		var seenTheme *ui.Theme
		tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 640, 400)
		tt.Frame()

		d.addSel()
		tt.Frame()

		if !tt.HasText("p. iv") {
			t.Fatalf("expected suggested page label p. iv in cite dialog: %v", tt.Texts())
		}
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()

		if len(d.items) != 1 || d.items[0].Locator != "iv" || d.items[0].Label != "page" {
			t.Fatalf("items after Down+Enter = %+v, want Locator=iv Label=page", d.items)
		}
		if !tt.HasText("Vaswani, 2021, p. iv") {
			t.Fatalf("expected updated bubble text with p. iv: %v", tt.Texts())
		}
	})

	t.Run("one-based-click-adopt", func(t *testing.T) {
		a := prefsTestApp(t)
		parentID, _, attIDs, attKeys := z11CiteSeedItemWithAttachments(t, a, "Deep Residual Learning", 1)
		tab := &readerTab{
			att:  attIDs[0],
			key:  attKeys[0],
			r:    z11CiteNewReader(10, 4),
			used: 1,
		}
		a.tabs().list = []*readerTab{tab}
		a.tabs().cur = tab

		d := newWordCiteDialog(a, nil)
		d.setRows(a.wordCiteRows([]int64{parentID}, 5))
		var seenTheme *ui.Theme
		tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 640, 400)
		tt.Frame()

		d.addSel()
		tt.Frame()

		if !tt.HasText("p. 5") {
			t.Fatalf("expected suggested 1-based page p. 5: %v", tt.Texts())
		}
		if err := tt.Click("p. 5"); err != nil {
			t.Fatalf("click suggestion p. 5: %v", err)
		}
		tt.Frame()

		if len(d.items) != 1 || d.items[0].Locator != "5" || d.items[0].Label != "page" {
			t.Fatalf("items after click = %+v, want Locator=5 Label=page", d.items)
		}
	})

	t.Run("manual-locator-not-overwritten", func(t *testing.T) {
		a := prefsTestApp(t)
		parentID, _, attIDs, attKeys := z11CiteSeedItemWithAttachments(t, a, "Transformer XL", 1)
		tab := &readerTab{
			att:  attIDs[0],
			key:  attKeys[0],
			r:    z11CiteNewReader(10, 4),
			used: 1,
		}
		a.tabs().list = []*readerTab{tab}
		a.tabs().cur = tab

		d := newWordCiteDialog(a, []wordint.CitationDialogItem{
			{ItemID: parentID, Title: "Transformer XL", Creators: "Vaswani", Year: "2021", Locator: "99", Label: "page"},
		})
		var seenTheme *ui.Theme
		tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 640, 400)
		tt.Frame()

		if tt.HasText("p. 5") {
			t.Fatalf("should not suggest p. 5 when locator is already set: %v", tt.Texts())
		}
		if d.items[0].Locator != "99" {
			t.Fatalf("manual locator overwritten: %+v", d.items[0])
		}
	})
}

func TestZ11CiteDialogAutoSuggestsMostRecentTabForSameParent(t *testing.T) {
	a := prefsTestApp(t)
	parentID, _, attIDs, attKeys := z11CiteSeedItemWithAttachments(t, a, "Multi-PDF Paper", 2)

	tab1 := &readerTab{
		att:  attIDs[0],
		key:  attKeys[0],
		r:    z11CiteNewReader(12, 2),
		used: 10,
	}
	tab2 := &readerTab{
		att:  attIDs[1],
		key:  attKeys[1],
		r:    z11CiteNewReader(12, 8),
		used: 50,
	}
	a.tabs().list = []*readerTab{tab1, tab2}
	a.tabs().cur = nil

	d1 := newWordCiteDialog(a, nil)
	d1.setRows(a.wordCiteRows([]int64{parentID}, 5))
	var seenTheme *ui.Theme
	tt1 := newV1Tester(t, wordDlgThemeView(a, d1.view, &seenTheme), 640, 400)
	tt1.Frame()
	d1.addSel()
	tt1.Frame()

	if !tt1.HasText("p. 9") {
		t.Fatalf("expected highest used tab page p. 9: %v", tt1.Texts())
	}

	a.tabs().cur = tab1
	d2 := newWordCiteDialog(a, nil)
	d2.setRows(a.wordCiteRows([]int64{parentID}, 5))
	tt2 := newV1Tester(t, wordDlgThemeView(a, d2.view, &seenTheme), 640, 400)
	tt2.Frame()
	d2.addSel()
	tt2.Frame()

	if !tt2.HasText("p. 3") {
		t.Fatalf("expected active cur tab page p. 3 over higher used tab: %v", tt2.Texts())
	}
}

func TestZ11CiteSwitchFromNoteDialogAnnotationToCitation(t *testing.T) {
	a := prefsTestApp(t)
	_, _, _, attKeys := z11CiteSeedItemWithAttachments(t, a, "Attention Is All You Need", 1)

	err := a.st.SaveAnnotation(context.Background(), reader.Annotation{
		Key:     "Z11ANN01",
		Version: 1,
		Data: reader.AnnotationData{
			ParentItem:          attKeys[0],
			AnnotationType:      "highlight",
			AnnotationText:      "Self-attention connects all positions with constant operations",
			AnnotationComment:   "Key complexity claim",
			AnnotationColor:     "#ffd400",
			AnnotationPageLabel: "42",
			AnnotationSortIndex: "00041|000000|00010",
			AnnotationPosition:  `{"pageIndex":41,"rects":[[10,10,60,22]]}`,
		},
	})
	if err != nil {
		t.Fatalf("SaveAnnotation: %v", err)
	}

	rows := a.wordNoteSearch("")
	if len(rows) != 1 {
		t.Fatalf("wordNoteSearch returned %d rows, want 1 annotation row: %+v", len(rows), rows)
	}

	d := newWordNoteDialog(a)
	d.setRows(rows)
	var seenTheme *ui.Theme
	tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 640, 420)
	tt.Frame()

	if !tt.HasText("改为插入引文") {
		t.Fatalf("missing switch-to-citation button in note dialog: %v", tt.Texts())
	}
	if err := tt.Click("改为插入引文"); err != nil {
		t.Fatalf("click 改为插入引文: %v", err)
	}
	tt.Frame()

	res := <-d.done
	if !res.ok {
		t.Fatalf("expected ok=true when switching annotation to citation, got %+v", res)
	}
}

func TestZ11CiteDialogsEnUSNoHan(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a := prefsTestApp(t)
	parentID, _, attIDs, attKeys := z11CiteSeedItemWithAttachments(t, a, "Attention Is All You Need", 1)
	tab := &readerTab{
		att:  attIDs[0],
		key:  attKeys[0],
		r:    z11CiteNewReader(10, 6),
		used: 1,
	}
	a.tabs().list = []*readerTab{tab}
	a.tabs().cur = tab

	assertNoHan := func(name string, texts []string) {
		t.Helper()
		for _, s := range texts {
			for _, r := range s {
				if r >= 0x4e00 && r <= 0x9fff {
					t.Fatalf("%s: unexpected Han character in en-US: %q", name, s)
				}
			}
		}
	}

	cite := newWordCiteDialog(a, []wordint.CitationDialogItem{
		{ItemID: parentID, Title: "Attention Is All You Need", Creators: "Vaswani", Year: "2021"},
	})
	ttCite := newV1Tester(t, a.wordDlgRoot(cite.view), 640, 400)
	ttCite.Frame()
	if !ttCite.HasText("p. 7") {
		t.Fatalf("expected p. 7 suggestion in en-US cite dialog: %v", ttCite.Texts())
	}
	assertNoHan("z11-cite-en", ttCite.Texts())

	err := a.st.SaveAnnotation(context.Background(), reader.Annotation{
		Key:     "Z11ANN02",
		Version: 1,
		Data: reader.AnnotationData{
			ParentItem:          attKeys[0],
			AnnotationType:      "highlight",
			AnnotationText:      "Scaled dot-product attention",
			AnnotationColor:     "#ffd400",
			AnnotationPageLabel: "7",
			AnnotationSortIndex: "00006|000000|00010",
			AnnotationPosition:  `{"pageIndex":6,"rects":[[10,10,60,22]]}`,
		},
	})
	if err != nil {
		t.Fatalf("SaveAnnotation: %v", err)
	}
	note := newWordNoteDialog(a)
	note.setRows(a.wordNoteSearch(""))
	ttNote := newV1Tester(t, a.wordDlgRoot(note.view), 640, 420)
	ttNote.Frame()
	if !ttNote.HasText("Cite Source") {
		t.Fatalf("expected Cite Source button in en-US note dialog: %v", ttNote.Texts())
	}
	assertNoHan("z11-note-en", ttNote.Texts())
}

func TestZ11CiteNoteRowToCitationItem(t *testing.T) {
	a := prefsTestApp(t)
	parentID, _, _, attKeys := z11CiteSeedItemWithAttachments(t, a, "Attention Is All You Need", 1)

	if err := a.st.SaveAnnotation(context.Background(), reader.Annotation{
		Key:     "Z11ANN03",
		Version: 1,
		Data: reader.AnnotationData{
			ParentItem:          attKeys[0],
			AnnotationType:      "highlight",
			AnnotationText:      "Positional encodings",
			AnnotationColor:     "#ffd400",
			AnnotationSortIndex: "00005|000000|00010",
			AnnotationPosition:  `{"pageIndex":5,"rects":[[10,10,60,22]]}`,
		},
	}); err != nil {
		t.Fatalf("SaveAnnotation: %v", err)
	}

	rows := a.wordNoteSearch("")
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	item := a.wordCiteItemForNoteRow(rows[0])
	if item.ItemID != parentID || item.Locator != "6" || item.Label != "page" {
		t.Fatalf("converted item = %+v, want ItemID=%d Locator=6 Label=page", item, parentID)
	}
	if item.Creators != "Vaswani" || item.Year != "2021" || item.Title != "Attention Is All You Need" {
		t.Fatalf("converted metadata = %+v", item)
	}
}

func z11CiteSeedItemWithTypedAttachment(t *testing.T, a *App, title, contentType, filename string) (int64, int64, string) {
	t.Helper()
	ctx := context.Background()
	saved, err := a.st.SaveItems(ctx, 1, []connector.ItemData{{
		ItemType: "book",
		Title:    title,
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Ashish", LastName: "Vaswani"}},
		Extra:    map[string]any{"date": "2021"},
	}})
	if err != nil {
		t.Fatalf("SaveItems parent: %v", err)
	}
	parentKey := saved[0].Key
	parentID, err := a.st.ItemIDByKey(1, parentKey)
	if err != nil || parentID == 0 {
		t.Fatalf("ItemIDByKey parent: %d %v", parentID, err)
	}
	savedAtt, err := a.st.SaveItems(ctx, 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  parentKey,
		LinkMode:    "imported_file",
		Title:       filename,
		ContentType: contentType,
		Filename:    filename,
	}})
	if err != nil {
		t.Fatalf("SaveItems att: %v", err)
	}
	attKey := savedAtt[0].Key
	attID, err := a.st.ItemIDByKey(1, attKey)
	if err != nil || attID == 0 {
		t.Fatalf("ItemIDByKey att: %d %v", attID, err)
	}
	return parentID, attID, attKey
}

func TestZ11CiteDialogUnloadedTabPageSuggestion(t *testing.T) {
	t.Run("unloaded-epub-with-progress-does-not-suggest", func(t *testing.T) {
		a := prefsTestApp(t)
		parentID, attID, attKey := z11CiteSeedItemWithTypedAttachment(t, a, "EPUB Book", "application/epub+zip", "book.epub")
		if err := a.st.SaveViewState(context.Background(), attKey, []byte(`{"chapter":4,"block":12,"offset":0,"pct":64,"progress":0.635}`)); err != nil {
			t.Fatalf("SaveViewState: %v", err)
		}
		tab := &readerTab{att: attID, key: attKey, used: 1}
		a.tabs().list = []*readerTab{tab}
		a.tabs().cur = tab

		d := newWordCiteDialog(a, []wordint.CitationDialogItem{
			{ItemID: parentID, Title: "EPUB Book", Creators: "Vaswani", Year: "2021"},
		})
		var seenTheme *ui.Theme
		tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 640, 400)
		tt.Frame()

		if tt.HasText("p. 1") {
			t.Fatalf("unloaded EPUB tab should not suggest p. 1: %v", tt.Texts())
		}
		if got := d.suggestedPage(parentID); got != "" {
			t.Fatalf("suggestedPage for unloaded EPUB = %q, want empty", got)
		}
	})

	t.Run("unloaded-pdf-missing-page-index-does-not-suggest", func(t *testing.T) {
		a := prefsTestApp(t)
		parentID, attID, attKey := z11CiteSeedItemWithTypedAttachment(t, a, "PDF Missing State", "application/pdf", "paper.pdf")
		if err := a.st.SaveViewState(context.Background(), attKey, []byte(`{"scale":"page-fit","rotation":0}`)); err != nil {
			t.Fatalf("SaveViewState: %v", err)
		}
		tab := &readerTab{att: attID, key: attKey, page: 0, used: 1}
		a.tabs().list = []*readerTab{tab}
		a.tabs().cur = tab

		d := newWordCiteDialog(a, []wordint.CitationDialogItem{
			{ItemID: parentID, Title: "PDF Missing State", Creators: "Vaswani", Year: "2021"},
		})
		var seenTheme *ui.Theme
		tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 640, 400)
		tt.Frame()

		if tt.HasText("p. 1") {
			t.Fatalf("unloaded PDF without pageIndex and tab.page==0 should not suggest p. 1: %v", tt.Texts())
		}
		if got := d.suggestedPage(parentID); got != "" {
			t.Fatalf("suggestedPage for unloaded PDF missing pageIndex = %q, want empty", got)
		}
	})

	t.Run("unloaded-pdf-explicit-zero-page-index-suggests-1", func(t *testing.T) {
		a := prefsTestApp(t)
		parentID, attID, attKey := z11CiteSeedItemWithTypedAttachment(t, a, "PDF Explicit Page Zero", "application/pdf", "paper.pdf")
		if err := a.st.SaveViewState(context.Background(), attKey, []byte(`{"pageIndex":0,"scale":"page-fit"}`)); err != nil {
			t.Fatalf("SaveViewState: %v", err)
		}
		tab := &readerTab{att: attID, key: attKey, page: 0, used: 1}
		a.tabs().list = []*readerTab{tab}
		a.tabs().cur = tab

		d := newWordCiteDialog(a, []wordint.CitationDialogItem{
			{ItemID: parentID, Title: "PDF Explicit Page Zero", Creators: "Vaswani", Year: "2021"},
		})
		var seenTheme *ui.Theme
		tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 640, 400)
		tt.Frame()

		if !tt.HasText("p. 1") {
			t.Fatalf("unloaded PDF with explicit pageIndex:0 should suggest p. 1: %v", tt.Texts())
		}
		if got := d.suggestedPage(parentID); got != "1" {
			t.Fatalf("suggestedPage for explicit pageIndex:0 = %q, want \"1\"", got)
		}
	})
}
