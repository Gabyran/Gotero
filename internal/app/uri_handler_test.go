package app

import (
	"context"
	"fmt"
	"testing"

	"gotero/internal/datadir"
	"gotero/internal/instance"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/sync"
)

func TestHandleURISelectItem(t *testing.T) {
	a, ids := rdTabsApp(t, 2)
	id1 := itemID(t, a.st, "ITEM0001")
	id2 := itemID(t, a.st, "ITEM0002")

	a.openTab(ids[0])
	if a.tabs().cur == nil {
		t.Fatal("expected reader tab to be open")
	}

	if err := a.HandleURI("gotero://select/items/ITEM0001"); err != nil {
		t.Fatalf("HandleURI select item1: %v", err)
	}
	if a.tabs().cur != nil {
		t.Fatal("expected reader tab to close back to library view")
	}
	if a.sig().selID.Peek() != id1 {
		t.Fatalf("selID = %d, want %d", a.sig().selID.Peek(), id1)
	}
	if d := a.sig().detail.Peek(); d == nil || d.Key != "ITEM0001" {
		t.Fatalf("detail = %+v, want ITEM0001", d)
	}

	if err := a.HandleURI("zotero://select/library/items/ITEM0002"); err != nil {
		t.Fatalf("HandleURI select item2: %v", err)
	}
	if a.sig().selID.Peek() != id2 {
		t.Fatalf("selID = %d, want %d", a.sig().selID.Peek(), id2)
	}
	if d := a.sig().detail.Peek(); d == nil || d.Key != "ITEM0002" {
		t.Fatalf("detail = %+v, want ITEM0002", d)
	}

	if err := a.HandleURI("gotero://select/items/NONEXIST"); err == nil {
		t.Fatal("expected error for missing item key")
	}
}

func TestHandleURISelectCollection(t *testing.T) {
	a, _ := rdTabsApp(t, 2)
	id2 := itemID(t, a.st, "ITEM0002")

	collID, err := a.st.CreateCollection("URI Collection", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.AddToCollection(collID, []int64{id2}); err != nil {
		t.Fatal(err)
	}
	_, collKey, err := a.st.CollectionRef(collID)
	if err != nil || collKey == "" {
		t.Fatalf("CollectionRef = %q, %v", collKey, err)
	}
	a.load()

	if err := a.HandleURI("zotero://select/library/collections/" + collKey); err != nil {
		t.Fatalf("HandleURI select collection: %v", err)
	}
	cur := a.sig().cur.Peek()
	if cur.kind != "coll" || cur.id != collID {
		t.Fatalf("cur scope = %+v, want coll %d", cur, collID)
	}
	wantNav := fmt.Sprintf("coll:%d", collID)
	if a.sig().nav.Peek() != wantNav {
		t.Fatalf("nav = %q, want %q", a.sig().nav.Peek(), wantNav)
	}
	items := a.sig().items.Peek()
	if len(items) != 1 || items[0].ID != id2 {
		t.Fatalf("collection items = %+v, want only ITEM0002 (%d)", items, id2)
	}

	if err := a.HandleURI("gotero://select/library/collections/MISSINGCOLL"); err == nil {
		t.Fatal("expected error for missing collection key")
	}
}

func TestHandleURIOpenPDFPageAndAnnotation(t *testing.T) {
	a, ids := rdTabsApp(t, 1)
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		return rdDemoReaderFor(t, a.st, tab.key, 12, a.st), nil
	}

	if err := a.st.PutObject(context.Background(), sync.Library{Type: sync.UserLibrary, ID: 1}, sync.TypeItem, &sync.Object{
		Key:     "BOOKNOATT",
		Version: 1,
		Synced:  true,
		Data:    map[string]any{"itemType": "book", "title": "Sin Adjunto"},
	}); err != nil {
		t.Fatal(err)
	}

	seedReader := rdDemoReaderFor(t, a.st, "ATT00001", 12, a.st)
	t.Cleanup(seedReader.close)
	ann := nreader.Annotation{
		Key:          "ANNOT001",
		Type:         nreader.TypeHighlight,
		Text:         "Target passage",
		Comment:      "Deep link target",
		Color:        "#ffd400",
		Page:         2,
		PageLabel:    "3",
		Rects:        []pdfapi.Rect{{X0: 72, Y0: 100, X1: 300, Y1: 114}},
		DateAdded:    "2026-01-01T00:00:00Z",
		DateModified: "2026-01-01T00:00:00Z",
	}
	ann.SortIndex = nreader.SortIndex(2, 0, ann.Rects)
	if err := a.st.SaveAnnotation(context.Background(), seedReader.toReader(ann)); err != nil {
		t.Fatal(err)
	}

	if err := a.HandleURI("gotero://open-pdf/items/ATT00001?page=3&annotation=ANNOT001"); err != nil {
		t.Fatalf("HandleURI open-pdf: %v", err)
	}
	if a.tabs().cur == nil || a.tabs().cur.att != ids[0] {
		t.Fatalf("active tab = %+v, want att %d", a.tabs().cur, ids[0])
	}
	r := a.activeReader()
	if r == nil {
		t.Fatal("expected activeReader after open-pdf")
	}
	if r.pending == nil || r.pending.page != 2 {
		t.Fatalf("pending = %+v, want page index 2", r.pending)
	}
	if r.active != "ANNOT001" || !r.annotSel.has("ANNOT001") {
		t.Fatalf("annotation not focused: active=%q sel=%+v", r.active, r.annotSel.keys)
	}

	tt := newV1Tester(t, a.rootView, 1240, 800)
	settle(tt, 6)
	if r.layout == nil {
		t.Fatal("expected layout after frame")
	}
	if got := r.currentPage(); got != 2 {
		t.Fatalf("currentPage after settle = %d, want 2", got)
	}

	if err := a.HandleURI("zotero://open-pdf/library/items/ITEM0001?page=6"); err != nil {
		t.Fatalf("HandleURI open-pdf already open tab: %v", err)
	}
	if got := r.currentPage(); got != 5 {
		t.Fatalf("currentPage after second jump = %d, want 5", got)
	}

	for _, badURI := range []string{
		"gotero://open-pdf/items/BOOKNOATT",
		"gotero://open-pdf/items/MISSINGATT",
		"gotero://open-pdf/items/ATT00001?page=-1",
		"gotero://select/items/../etc/passwd",
		"http://select/items/ITEM0001",
	} {
		if err := a.HandleURI(badURI); err == nil {
			t.Fatalf("HandleURI(%q) succeeded, want error", badURI)
		}
	}
}

func TestSingleInstanceDeepLinkRouting(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv(datadir.EnvConfig, cfgDir)

	a1, _ := rdTabsApp(t, 1)
	t.Cleanup(a1.releaseSingleInstance)
	if !a1.acquireSingleInstance() {
		t.Fatal("primary instance failed to acquire lock")
	}

	a2 := &App{dir: t.TempDir()}
	a2.forwardArgs([]string{"zotero://select/items/ITEM0001", "/tmp/nonexistent-style.csl"})

	msgs := instance.Pop(a1.incomingDir())
	if len(msgs) != 1 {
		t.Fatalf("incoming msgs = %d, want 1", len(msgs))
	}
	a1.handleIncomingArgs(msgs[0])

	wantID := itemID(t, a1.st, "ITEM0001")
	if a1.sig().selID.Peek() != wantID {
		t.Fatalf("selID after IPC = %d, want %d", a1.sig().selID.Peek(), wantID)
	}

	a1.handleIncomingArgs([]string{"gotero://select/items/NOPE1234"})
	if a1.sig().status.Peek() == "" {
		t.Fatal("expected status error message on failed deep link")
	}
}

func TestOnOpenURLLifecycle(t *testing.T) {
	a, _ := rdTabsApp(t, 2)
	id1 := itemID(t, a.st, "ITEM0001")
	id2 := itemID(t, a.st, "ITEM0002")

	a.onOpenURL("gotero://select/items/ITEM0001")
	if a.sig().selID.Peek() != 0 {
		t.Fatalf("selID before window ready = %d, want 0 (queued)", a.sig().selID.Peek())
	}

	a.flushPendingURLs()
	if a.sig().selID.Peek() != id1 {
		t.Fatalf("selID after flushPendingURLs = %d, want %d", a.sig().selID.Peek(), id1)
	}

	a.onOpenURL("zotero://select/items/ITEM0002")
	if a.sig().selID.Peek() != id2 {
		t.Fatalf("selID after warm onOpenURL = %d, want %d", a.sig().selID.Peek(), id2)
	}

	a.onOpenURL("gotero://select/items/MISSING99")
	if a.sig().status.Peek() == "" {
		t.Fatal("expected status error message on invalid onOpenURL")
	}
}

