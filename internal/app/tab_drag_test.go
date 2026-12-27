package app

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"gotero/internal/platform"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

type z11TabStripEnv struct {
	dir     string
	a       *App
	created *[]*z11WinFakeMainWin
	hostWin *z11WinFakeMainWin
	colls   map[string]int64
	items   map[string]int64
	atts    []int64
	epubAtt int64
	snapAtt int64
	noteID  int64
}

func z11TabStripNewEnv(t *testing.T) *z11TabStripEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 1)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		if err := st.PutObject(ctx, testLib, typ, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put(sync.TypeCollection, "TSCOLALP", map[string]any{"name": "Alpha", "parentCollection": false})
	put(sync.TypeCollection, "TSCOLBET", map[string]any{"name": "Beta", "parentCollection": false})

	books := []struct {
		key, title, last, date string
		colls                  []any
	}{
		{key: "TSBOOK01", title: "Quantum Mechanics Primer", last: "Dirac", date: "1930", colls: []any{"TSCOLALP"}},
		{key: "TSBOOK02", title: "Quantum Electrodynamics", last: "Feynman", date: "1965", colls: []any{"TSCOLALP"}},
		{key: "TSBOOK03", title: "Statistical Thermodynamics", last: "Gibbs", date: "1902", colls: []any{"TSCOLBET"}},
	}
	for i, b := range books {
		put(sync.TypeItem, b.key, map[string]any{
			"itemType":     "book",
			"title":        b.title,
			"date":         b.date,
			"creators":     []any{map[string]any{"creatorType": "author", "lastName": b.last, "firstName": "A"}},
			"collections":  b.colls,
			"dateAdded":    "2025-01-01 00:00:00",
			"dateModified": "2025-01-01 00:00:00",
		})
		attKey := fmt.Sprintf("TSATTP0%d", i+1)
		fname := fmt.Sprintf("ts_paper%d.pdf", i+1)
		put(sync.TypeItem, attKey, map[string]any{
			"itemType":    "attachment",
			"parentItem":  b.key,
			"linkMode":    "imported_file",
			"title":       fname,
			"contentType": "application/pdf",
			"filename":    fname,
		})
		attPath := filepath.Join(dir, "storage", attKey, fname)
		if err := os.MkdirAll(filepath.Dir(attPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(attPath, []byte("%PDF-1.4"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	put(sync.TypeItem, "TSBOOK04", map[string]any{
		"itemType":     "book",
		"title":        "Electrodynamics EPUB",
		"date":         "1975",
		"creators":     []any{map[string]any{"creatorType": "author", "lastName": "Jackson", "firstName": "J"}},
		"dateAdded":    "2025-01-01 00:00:00",
		"dateModified": "2025-01-01 00:00:00",
	})
	put(sync.TypeItem, "TSATTEP1", map[string]any{
		"itemType":    "attachment",
		"parentItem":  "TSBOOK04",
		"linkMode":    "imported_file",
		"title":       "jackson.epub",
		"contentType": "application/epub+zip",
		"filename":    "jackson.epub",
	})
	epubPath := filepath.Join(dir, "storage", "TSATTEP1", "jackson.epub")
	if err := os.MkdirAll(filepath.Dir(epubPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(epubPath, []byte("epub"), 0o644); err != nil {
		t.Fatal(err)
	}

	put(sync.TypeItem, "TSBOOK05", map[string]any{
		"itemType":     "webpage",
		"title":        "Archive Snapshot Entry",
		"date":         "2024",
		"dateAdded":    "2025-01-01 00:00:00",
		"dateModified": "2025-01-01 00:00:00",
	})
	put(sync.TypeItem, "TSATTSN1", map[string]any{
		"itemType":    "attachment",
		"parentItem":  "TSBOOK05",
		"linkMode":    "imported_url",
		"title":       "snapshot.html",
		"contentType": "text/html",
		"filename":    "snapshot.html",
	})
	snapPath := filepath.Join(dir, "storage", "TSATTSN1", "snapshot.html")
	if err := os.MkdirAll(filepath.Dir(snapPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapPath, []byte("<html><body>snap</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	put(sync.TypeItem, "TSNOTE01", map[string]any{
		"itemType":     "note",
		"note":         "<p>Standalone Research Note</p>",
		"dateAdded":    "2025-01-01 00:00:00",
		"dateModified": "2025-01-01 00:00:00",
	})
	st.Close()

	st2, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st2.Close() })
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)

	a := &App{
		dir:        dir,
		st:         st2,
		sort:       "title",
		sel:        -1,
		row:        -1,
		hitSel:     -1,
		cmdSel:     -1,
		menuOS:     platform.Darwin,
		plugins:    host,
		ocrJobs:    map[string]*ocrJob{},
		pdf2zhJobs: map[string]*pdf2zhJob{},
	}
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		return demoReaderFor(t, st2, tab.key, 12, nil), nil
	}
	a.tabs().loadFlow = func(_ *readerTab) (*flowReader, error) {
		return &flowReader{}, nil
	}
	created := z11WinInstallFakeFactory(a)
	hostWin := &z11WinFakeMainWin{
		opts:   mygo.WindowOptions{Title: "Gotero", Width: 1240, Height: 800, StateKey: "main"},
		title:  "Gotero",
		bounds: mygo.Rectangle{X: 100, Y: 80, Width: 1240, Height: 800},
	}
	a.bindMainWindow(hostWin)
	t.Cleanup(func() {
		a.windows().quitting = true
		a.eachWindow(func(w *App) {
			w.closeAllTabs()
		})
	})
	a.load()

	env := &z11TabStripEnv{
		dir:     dir,
		a:       a,
		created: created,
		hostWin: hostWin,
		colls:   map[string]int64{},
		items:   map[string]int64{},
	}
	rc, err := st2.Query(`SELECT id, key FROM collections`)
	if err != nil {
		t.Fatal(err)
	}
	for rc.Next() {
		env.colls[rc.Str("key")] = rc.Int("id")
	}
	ri, err := st2.Query(`SELECT id, key FROM items`)
	if err != nil {
		t.Fatal(err)
	}
	for ri.Next() {
		env.items[ri.Str("key")] = ri.Int("id")
	}
	for i := 1; i <= 3; i++ {
		env.atts = append(env.atts, env.items[fmt.Sprintf("TSATTP0%d", i)])
	}
	env.epubAtt = env.items["TSATTEP1"]
	env.snapAtt = env.items["TSATTSN1"]
	env.noteID = env.items["TSNOTE01"]
	return env
}

func z11TabStripDragHold(tt *ui.Tester, from, to ui.Point) {
	tt.Press(from, 0)
	for i := 1; i <= 6; i++ {
		f := float32(i) / 6
		tt.MoveTo(ui.Point{X: from.X + (to.X-from.X)*f, Y: from.Y + (to.Y-from.Y)*f})
	}
}

func TestZ11TabStripContractSignatures(t *testing.T) {
	if tabSwitchDelay != 600*time.Millisecond {
		t.Fatalf("tabSwitchDelay = %v, want 600ms", tabSwitchDelay)
	}
	if tabTearOffDistance != 40 {
		t.Fatalf("tabTearOffDistance = %d, want 40", tabTearOffDistance)
	}
	if tabDragFormat != transfer.Format("application/x-gotero-tab") {
		t.Fatalf("tabDragFormat = %q, want application/x-gotero-tab", tabDragFormat)
	}
	var (
		_ func(*App, ui.Element, *readerTab)     = (*App).bindTabDrag
		_ func(*App, tabDrag, int)               = (*App).acceptTabDrop
		_ func(*App, tabDrag, transfer.Result)   = (*App).finishTabDrag
		_ func(mygo.Rectangle, image.Point) bool = tabTearsOff
		_ func(*App, ui.Element, *readerTab)     = (*App).bindTabHoverSwitch
		_ func(*App, any, int) bool              = (*App).dropOnTabStrip
	)
}

func TestZ11TabStripCrossWindowAcceptTabDropAndSameWindowPinnedGuard(t *testing.T) {
	env := z11TabStripNewEnv(t)
	a := env.a
	a.openTab(env.atts[0])
	a.openTab(env.atts[1])
	a.openTab(env.atts[2])
	tab0, tab1, tab2 := a.tabs().list[0], a.tabs().list[1], a.tabs().list[2]

	b := a.openMainWindow(newWindowOptions{})
	bLib := b.openLibraryTab(libTabState{Nav: fmt.Sprintf("coll:%d", env.colls["TSCOLBET"])})

	b.acceptTabDrop(tabDrag{tab: tab1, from: a}, 0)
	if !slices.Equal(tabAtts(a.tabs()), []int64{env.atts[0], env.atts[2]}) {
		t.Fatalf("window A tabs after cross-window move = %v, want [%d %d]", tabAtts(a.tabs()), env.atts[0], env.atts[2])
	}
	if len(b.tabs().list) != 2 || b.tabs().list[0] != tab1 || b.tabs().list[1] != bLib {
		t.Fatalf("window B tabs after acceptTabDrop at index 0 = %+v", b.tabs().list)
	}
	if b.tabs().cur != tab1 {
		t.Fatalf("window B cur = %+v, want moved tab1", b.tabs().cur)
	}

	a.setTabPinned(tab0, true)
	extraLib := a.openLibraryTab(libTabState{Nav: fmt.Sprintf("coll:%d", env.colls["TSCOLALP"])})
	if len(a.tabs().list) != 3 || a.tabs().list[0] != tab0 || a.tabs().list[1] != tab2 || a.tabs().list[2] != extraLib {
		t.Fatalf("unexpected window A list before reorder: %+v", a.tabs().list)
	}

	a.acceptTabDrop(tabDrag{tab: extraLib, from: a}, 1)
	if a.tabs().list[0] != tab0 || a.tabs().list[1] != extraLib || a.tabs().list[2] != tab2 {
		t.Fatalf("same-window reorder failed: [%v, %v, %v]", a.tabs().list[0].key, a.tabs().list[1].key, a.tabs().list[2].key)
	}

	a.acceptTabDrop(tabDrag{tab: tab2, from: a}, 0)
	if a.tabs().list[0] != tab0 {
		t.Fatalf("unpinned tab moved before pinned tab: first=%+v, want pinned %+v", a.tabs().list[0], tab0)
	}
	if a.tabs().list[1] != tab2 || a.tabs().list[2] != extraLib {
		t.Fatalf("unpinned tab should clamp to first unpinned slot: got [%v, %v, %v]",
			a.tabs().list[0].key, a.tabs().list[1].key, a.tabs().list[2].key)
	}
}

func TestZ11TabStripBindTabDragAndTearOffRules(t *testing.T) {
	strip := mygo.Rectangle{X: 100, Y: 80, Width: 1240, Height: 34}
	if tabTearsOff(strip, image.Point{X: 300, Y: 95}) {
		t.Fatal("point inside strip must not tear off")
	}
	if tabTearsOff(strip, image.Point{X: 300, Y: 80 + 34 + 20}) {
		t.Fatal("point 20 DIP from strip must not tear off")
	}
	if tabTearsOff(strip, image.Point{X: 300, Y: 80 + 34 + 40}) {
		t.Fatal("point at exact 40 DIP boundary must not tear off")
	}
	if !tabTearsOff(strip, image.Point{X: 300, Y: 80 + 34 + 41}) {
		t.Fatal("point 41 DIP from strip must tear off")
	}
	if !tabTearsOff(strip, image.Point{X: 100 - 30, Y: 80 - 30}) {
		t.Fatal("diagonal 30x30 (>40 Euclidean DIP) from strip must tear off")
	}

	env := z11TabStripNewEnv(t)
	a := env.a
	a.openTab(env.atts[0])
	a.openTab(env.atts[1])
	tab1 := a.tabs().list[1]

	tt := newV1Tester(t, a.rootView, 1240, 800)
	wp3bSettle(tt, 4)

	tabRect, ok := tt.Find(tab1.title)
	if !ok {
		t.Fatalf("missing tab %q", tab1.title)
	}
	c := tabRect.Center()
	z11TabStripDragHold(tt, c, ui.Point{X: c.X + 24, Y: c.Y + 12})
	dd := tt.DataDrag()
	if dd == nil {
		t.Fatal("expected native DataDrag from bindTabDrag")
	}
	if dd.Options.Operations != transfer.Move {
		t.Fatalf("DragOptions.Operations = %v, want Move", dd.Options.Operations)
	}
	if !slices.Contains(dd.Data.Formats(), tabDragFormat) {
		t.Fatalf("DataDrag formats = %v, want %q", dd.Data.Formats(), tabDragFormat)
	}
	localDrag, ok := dd.Local.(tabDrag)
	if !ok || localDrag.tab != tab1 || localDrag.from != a {
		t.Fatalf("DataDrag.Local = %#v, want tabDrag{tab: tab1, from: a}", dd.Local)
	}

	tt.Key(0, ui.KeyEscape)
	tt.Release(ui.Point{X: c.X + 24, Y: c.Y + 12})
	if len(a.windows().apps) != 1 || len(*env.created) != 0 || len(a.tabs().list) != 2 {
		t.Fatalf("Esc during drag must never open new window: apps=%d created=%d tabs=%d",
			len(a.windows().apps), len(*env.created), len(a.tabs().list))
	}

	d := tabDrag{tab: tab1, from: a}
	a.finishTabDrag(d, transfer.Result{
		Canceled: true,
		Escaped:  true,
		Point:    image.Point{X: 500, Y: 500},
	})
	if len(a.windows().apps) != 1 {
		t.Fatal("Escaped result must not tear off")
	}

	a.finishTabDrag(d, transfer.Result{
		Canceled: true,
		Escaped:  false,
		Point:    image.Point{X: 300, Y: 80 + 34 + 20},
	})
	if len(a.windows().apps) != 1 {
		t.Fatal("20 DIP from tab strip must not tear off")
	}

	a.finishTabDrag(d, transfer.Result{
		Operation: transfer.Move,
		Canceled:  false,
		Point:     image.Point{X: 500, Y: 500},
	})
	if len(a.windows().apps) != 1 {
		t.Fatal("accepted drop (!Canceled) must not tear off")
	}

	a.finishTabDrag(d, transfer.Result{
		Canceled: true,
		Escaped:  false,
		Point:    image.Point{X: 460, Y: 380},
	})
	if len(a.windows().apps) != 2 || len(*env.created) != 1 {
		t.Fatalf("far release should tear off into new window: apps=%d created=%d", len(a.windows().apps), len(*env.created))
	}
	tornWin := a.windows().apps[1]
	if !tornWin.tabs().noHome || len(tornWin.tabs().list) != 1 || tornWin.tabs().list[0] != tab1 {
		t.Fatalf("torn-off window state = noHome:%v list:%+v", tornWin.tabs().noHome, tornWin.tabs().list)
	}
	gotPos := (*env.created)[0].opts.Position
	if gotPos == nil || gotPos.X != 460 || gotPos.Y != 380 {
		t.Fatalf("torn-off window Position = %+v, want (460, 380)", gotPos)
	}

	tornWin.finishTabDrag(tabDrag{tab: tab1, from: tornWin}, transfer.Result{
		Canceled: true,
		Escaped:  false,
		Point:    image.Point{X: 800, Y: 700},
	})
	if len(a.windows().apps) != 2 {
		t.Fatalf("single-tab window must not tear off into another window: apps=%d", len(a.windows().apps))
	}
}

func TestZ11TabStripHoverSwitchTimingLeaveAndPrefGuard(t *testing.T) {
	env := z11TabStripNewEnv(t)
	a := env.a
	a.openTab(env.atts[0])
	a.openTab(env.atts[1])
	tab0, tab1 := a.tabs().list[0], a.tabs().list[1]
	a.selectTab(nil)

	tt := newV1Tester(t, a.rootView, 1240, 800)
	wp3bSettle(tt, 4)

	itemRect, ok := tt.Find("Quantum Mechanics Primer")
	if !ok {
		t.Fatalf("missing item row in library: %v", tt.Texts())
	}
	tab0Rect, ok := tt.Find(tab0.title)
	if !ok {
		t.Fatalf("missing tab0 %q", tab0.title)
	}

	srcPt := itemRect.Center()
	tt.Press(srcPt, 0)
	tt.MoveTo(ui.Point{X: srcPt.X + 16, Y: srcPt.Y})
	hoverStart := tt.Now()
	tt.MoveTo(tab0Rect.Center())
	if rem, hasTimer := tt.NextTimer(); !hasTimer || tt.Now().Add(rem).Sub(hoverStart) != 600*time.Millisecond {
		t.Fatalf("hover timer due at +%v (has=%v), want +600ms", tt.Now().Add(rem).Sub(hoverStart), hasTimer)
	}
	tt.Advance(599*time.Millisecond - 32*time.Millisecond)
	if elapsed := tt.Now().Sub(hoverStart); elapsed != 599*time.Millisecond {
		t.Fatalf("expected tester clock at +599ms, got +%v", elapsed)
	}
	if a.tabs().cur != nil {
		t.Fatalf("hover switched early at 599ms: cur=%+v", a.tabs().cur)
	}
	tt.Advance(1 * time.Millisecond)
	if a.tabs().cur != tab0 {
		t.Fatalf("hover did not switch at 600ms: cur=%+v, want %+v", a.tabs().cur, tab0)
	}
	tt.Release(tab0Rect.Center())
	wp3bSettle(tt, 2)

	a.selectTab(nil)
	wp3bSettle(tt, 3)

	collRect, ok := tt.Find("Alpha")
	if !ok {
		t.Fatalf("missing collection Alpha: %v", tt.Texts())
	}
	tab1Rect, ok := tt.Find(tab1.title)
	if !ok {
		t.Fatalf("missing tab1 %q", tab1.title)
	}
	z11TabStripDragHold(tt, collRect.Center(), tab1Rect.Center())
	tt.Advance(300 * time.Millisecond)
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(600 * time.Millisecond)
	if a.tabs().cur != nil {
		t.Fatalf("leaving tab before 600ms must cancel hover switch: cur=%+v", a.tabs().cur)
	}
	tt.Release(ui.Point{X: 600, Y: 400})
	wp3bSettle(tt, 2)

	if err := a.setWinPref(prefTabsDragSwitch, "false"); err != nil {
		t.Fatal(err)
	}
	itemRect2, ok := tt.Find("Quantum Mechanics Primer")
	if !ok {
		t.Fatal("missing item row for disabled pref check")
	}
	tab0Rect2, ok := tt.Find(tab0.title)
	if !ok {
		t.Fatal("missing tab0 for disabled pref check")
	}
	z11TabStripDragHold(tt, itemRect2.Center(), tab0Rect2.Center())
	tt.Advance(700 * time.Millisecond)
	if a.tabs().cur != nil {
		t.Fatalf("hover switched despite tabs.dragSwitch=false: cur=%+v", a.tabs().cur)
	}
	tt.Release(tab0Rect2.Center())
}

func TestZ11TabStripDropBlankAreaOpensCollectionTwoPDFsAndNote(t *testing.T) {
	env := z11TabStripNewEnv(t)
	a := env.a
	tt := newV1Tester(t, a.rootView, 1240, 800)
	wp3bSettle(tt, 4)

	barRect, ok := tt.Find("标签栏")
	if !ok {
		t.Fatal("missing 标签栏")
	}
	blankPt := ui.Point{X: barRect.X + barRect.W - 180, Y: barRect.Y + barRect.H/2}

	collRect, ok := tt.Find("Alpha")
	if !ok {
		t.Fatalf("missing collection Alpha: %v", tt.Texts())
	}
	z11TabStripDragHold(tt, collRect.Center(), blankPt)
	tt.Release(blankPt)
	wp3bSettle(tt, 3)

	alphaNav := fmt.Sprintf("coll:%d", env.colls["TSCOLALP"])
	if len(a.tabs().list) != 1 || a.tabs().cur != a.tabs().list[0] {
		t.Fatalf("dropping collection onto blank tab strip did not open & activate tab: list=%+v", a.tabs().list)
	}
	if a.tabs().list[0].kind != tabLibrary || a.tabs().list[0].lib == nil || a.tabs().list[0].lib.Nav != alphaNav {
		t.Fatalf("opened library tab = %+v, want Nav=%q", a.tabs().list[0], alphaNav)
	}

	a.selectTab(nil)
	wp3bSettle(tt, 3)

	a.lv().chosen.Replace(env.items["TSBOOK01"], env.items["TSBOOK02"])
	tt.Frame()
	rowRect, ok := tt.Find("Quantum Mechanics Primer")
	if !ok {
		t.Fatalf("missing Quantum Mechanics Primer row: %v", tt.Texts())
	}
	barRect, _ = tt.Find("标签栏")
	blankPt = ui.Point{X: barRect.X + barRect.W - 180, Y: barRect.Y + barRect.H/2}
	z11TabStripDragHold(tt, rowRect.Center(), blankPt)
	tt.Release(blankPt)
	wp3bSettle(tt, 5)

	var gotReaderAtts []int64
	for _, tab := range a.tabs().list {
		if tab.kind == tabReader {
			gotReaderAtts = append(gotReaderAtts, tab.att)
		}
	}
	if !slices.Equal(gotReaderAtts, []int64{env.atts[1], env.atts[0]}) {
		t.Fatalf("dropping 2 PDF items onto blank tab strip opened reader atts = %v, want [%d %d]",
			gotReaderAtts, env.atts[1], env.atts[0])
	}

	if !a.dropOnTabStrip(libItemsDrag{ids: []int64{env.items["TSBOOK04"], env.items["TSBOOK05"]}}, -1) {
		t.Fatal("dropOnTabStrip returned false for EPUB + Snapshot items")
	}
	gotReaderAtts = nil
	for _, tab := range a.tabs().list {
		if tab.kind == tabReader {
			gotReaderAtts = append(gotReaderAtts, tab.att)
		}
	}
	if !slices.Contains(gotReaderAtts, env.epubAtt) || !slices.Contains(gotReaderAtts, env.snapAtt) {
		t.Fatalf("EPUB and Snapshot attachments not opened via dropOnTabStrip: %v", gotReaderAtts)
	}

	if !a.dropOnTabStrip(libItemsDrag{ids: []int64{env.noteID}}, -1) {
		t.Fatal("dropOnTabStrip returned false for note item")
	}
	var foundNote *readerTab
	for _, tab := range a.tabs().list {
		if tab.kind == tabNote && tab.item == env.noteID {
			foundNote = tab
			break
		}
	}
	if foundNote == nil || a.tabs().cur != foundNote {
		t.Fatalf("note item drop did not open & select tabNote: list=%+v cur=%+v", a.tabs().list, a.tabs().cur)
	}
}

func z11TabStripCountKind(list []*readerTab, kind tabKind) int {
	n := 0
	for _, t := range list {
		if t != nil && t.kind == kind {
			n++
		}
	}
	return n
}

func TestZ11TabStripDeduplicatesNoteAndAdvTabsAndGuardsClosedTargetOnCrossWindowMove(t *testing.T) {
	t.Run("acceptTabDrop_dedupes_note_tab", func(t *testing.T) {
		env := z11TabStripNewEnv(t)
		a := env.a
		noteKey := fmt.Sprintf("note:%d", env.noteID)
		noteA := &readerTab{key: noteKey, kind: tabNote, item: env.noteID, title: "Standalone Research Note"}
		a.attachTab(noteA, -1)
		a.openTab(env.atts[0])
		tab0 := a.tabs().list[1]
		if a.tabs().cur != tab0 {
			t.Fatalf("expected tab0 active in A, got %+v", a.tabs().cur)
		}

		b := a.openMainWindow(newWindowOptions{})
		noteB := &readerTab{key: noteKey, kind: tabNote, item: env.noteID, title: "Standalone Research Note"}
		b.attachTab(noteB, -1)
		b.selectTab(noteB)

		a.acceptTabDrop(tabDrag{tab: noteB, from: b}, -1)
		if got := z11TabStripCountKind(a.tabs().list, tabNote); got != 1 {
			t.Fatalf("cross-window acceptTabDrop duplicated tabNote in A: count=%d list=%+v", got, a.tabs().list)
		}
		if a.tabs().cur != noteA {
			t.Fatalf("acceptTabDrop did not focus existing noteA in A: cur=%+v, want %+v", a.tabs().cur, noteA)
		}
		if len(b.tabs().list) != 0 {
			t.Fatalf("noteB was not removed from B: b.list=%+v", b.tabs().list)
		}
	})

	t.Run("menu_move_dedupes_note_and_closes_nohome_source", func(t *testing.T) {
		env := z11TabStripNewEnv(t)
		a := env.a
		noteKey := fmt.Sprintf("note:%d", env.noteID)
		noteA := &readerTab{key: noteKey, kind: tabNote, item: env.noteID, title: "Standalone Research Note"}
		a.attachTab(noteA, -1)
		a.openTab(env.atts[0])
		tab0 := a.tabs().list[1]

		noteC := &readerTab{key: noteKey, kind: tabNote, item: env.noteID, title: "Standalone Research Note"}
		c := a.openMainWindow(newWindowOptions{
			Tabs:   []*readerTab{noteC},
			NoHome: true,
		})
		ttA := newV1Tester(t, a.rootView, 1240, 800)
		wp3bSettle(ttA, 3)
		ttC := newV1Tester(t, c.rootView, 1240, 800)
		wp3bSettle(ttC, 3)

		tabMenuOpen(t, ttC, noteC.title)
		if err := ttC.Click("移到窗口"); err != nil {
			t.Fatalf("open 移到窗口 in C: %v", err)
		}
		wp3bSettle(ttC, 2)
		if err := ttC.Click(tab0.title); err != nil {
			t.Fatalf("click window A (%q) in C submenu: %v", tab0.title, err)
		}
		wp3bSettle(ttC, 3)
		wp3bSettle(ttA, 3)

		if got := z11TabStripCountKind(a.tabs().list, tabNote); got != 1 {
			t.Fatalf("menu 移到窗口 duplicated tabNote in A: count=%d list=%+v", got, a.tabs().list)
		}
		if a.tabs().cur != noteA {
			t.Fatalf("menu 移到窗口 did not activate existing noteA in A: cur=%+v", a.tabs().cur)
		}
		if c.isLiveWindow() {
			t.Fatal("single-tab NoHome window C should close when its duplicate note tab moves into A")
		}
	})

	t.Run("dedupes_advanced_tab_on_drop_and_menu", func(t *testing.T) {
		env := z11TabStripNewEnv(t)
		a := env.a
		advA := &readerTab{key: "adv:1", kind: tabAdvanced, title: "高级搜索"}
		a.attachTab(advA, -1)
		a.openTab(env.atts[0])
		tab0 := a.tabs().list[1]

		b := a.openMainWindow(newWindowOptions{})
		advB := &readerTab{key: "adv:2", kind: tabAdvanced, title: "高级搜索"}
		b.attachTab(advB, -1)
		b.selectTab(advB)

		a.acceptTabDrop(tabDrag{tab: advB, from: b}, 0)
		if got := z11TabStripCountKind(a.tabs().list, tabAdvanced); got != 1 {
			t.Fatalf("cross-window acceptTabDrop duplicated tabAdvanced in A: count=%d list=%+v", got, a.tabs().list)
		}
		if a.tabs().cur != advA {
			t.Fatalf("acceptTabDrop did not activate existing advA in A: cur=%+v", a.tabs().cur)
		}
		if z11TabStripCountKind(b.tabs().list, tabAdvanced) != 0 {
			t.Fatalf("advB was not removed from B: b.list=%+v", b.tabs().list)
		}

		a.selectTab(tab0)
		advB2 := &readerTab{key: "adv:3", kind: tabAdvanced, title: "高级搜索"}
		b.attachTab(advB2, -1)
		b.moveTabOrHomeToWindow(advB2, a)
		if got := z11TabStripCountKind(a.tabs().list, tabAdvanced); got != 1 || a.tabs().cur != advA {
			t.Fatalf("moveTabOrHomeToWindow duplicated or failed to activate advA: count=%d cur=%+v", got, a.tabs().cur)
		}
	})

	t.Run("guards_closed_target_window_on_menu_and_drop", func(t *testing.T) {
		env := z11TabStripNewEnv(t)
		a := env.a
		a.openTab(env.atts[0])
		tab0 := a.tabs().list[0]

		betaState := libTabState{Nav: fmt.Sprintf("coll:%d", env.colls["TSCOLBET"])}
		d := a.openMainWindow(newWindowOptions{Library: &betaState})
		dWin := (*env.created)[len(*env.created)-1]
		a.selectTab(tab0)

		ttA := newV1Tester(t, a.rootView, 1240, 800)
		wp3bSettle(ttA, 3)

		tabMenuOpen(t, ttA, tab0.title)
		if err := ttA.Click("移到窗口"); err != nil {
			t.Fatalf("open 移到窗口 in A: %v", err)
		}
		wp3bSettle(ttA, 2)
		dWin.Close()
		if d.isLiveWindow() {
			t.Fatal("expected window D to be closed")
		}
		if err := ttA.Click("Beta"); err != nil {
			t.Fatalf("click stale Beta target after D closed: %v", err)
		}
		wp3bSettle(ttA, 2)
		if a.tabIndex(tab0) < 0 {
			t.Fatal("tab0 must not be detached into already-closed window D via stale menu item")
		}
		d.acceptTabDrop(tabDrag{tab: tab0, from: a}, 0)
		if a.tabIndex(tab0) < 0 || len(d.tabs().list) != 0 {
			t.Fatalf("acceptTabDrop on closed window D must be ignored: a.idx=%d d.list=%+v", a.tabIndex(tab0), d.tabs().list)
		}
	})
}

func TestZ11TabStripGroupHeaderDedupeAndAdvSnapshotTransfer(t *testing.T) {
	t.Run("vertical_rail_group_header_cross_window_note_drop_dedupes_and_joins_group", func(t *testing.T) {
		env := z11TabStripNewEnv(t)
		a := env.a
		if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
			t.Fatal(err)
		}
		a.openTab(env.atts[0])
		tab0 := a.tabs().list[0]
		grp := a.addTabToNewGroup(tab0)
		a.renameTabGroup(grp.ID, "研读组")

		noteA := a.openNoteTab(env.noteID)
		if noteA == nil || noteA.group != "" {
			t.Fatalf("unexpected noteA = %+v", noteA)
		}
		a.selectTab(tab0)

		b := a.openMainWindow(newWindowOptions{})
		noteKey := fmt.Sprintf("note:%d", env.noteID)
		noteB := &readerTab{
			key:   noteKey,
			kind:  tabNote,
			item:  env.noteID,
			title: noteA.title,
		}
		b.attachTab(noteB, -1)
		b.selectTab(noteB)

		tt := newV1Tester(t, func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Box().Label("外窗笔记拖拽源").Style(s.Width(24), s.Height(24), s.NoShrink(true)).Drag(tabDrag{tab: noteB, from: b})
				ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill)).Children(a.rootView)
			})
		}, 1264, 800)
		wp3bSettle(tt, 4)

		srcRect, ok := tt.Find("外窗笔记拖拽源")
		if !ok {
			t.Fatal("missing 外窗笔记拖拽源")
		}
		hdrRect, ok := tt.Find("标签组 研读组")
		if !ok {
			t.Fatalf("missing 标签组 研读组 header in vertical rail: %v", tt.Texts())
		}
		z11TabStripDragHold(tt, srcRect.Center(), hdrRect.Center())
		tt.Release(hdrRect.Center())
		wp3bSettle(tt, 4)

		if got := z11TabStripCountKind(a.tabs().list, tabNote); got != 1 {
			t.Fatalf("group header cross-window drop duplicated tabNote in A: count=%d list=%+v", got, a.tabs().list)
		}
		if noteA.group != grp.ID {
			t.Fatalf("deduped noteA was not added to group %q: got group=%q", grp.ID, noteA.group)
		}
		if a.tabs().cur != noteA {
			t.Fatalf("expected noteA focused in A, got %+v", a.tabs().cur)
		}
		if len(b.tabs().list) != 0 {
			t.Fatalf("noteB was not removed from B: b.list=%+v", b.tabs().list)
		}
	})

	t.Run("acceptTabDrop_transfers_adv_conditions_and_results_to_active_blank_adv_tab", func(t *testing.T) {
		env := z11TabStripNewEnv(t)
		a := env.a
		a.openAdvancedIn(advOpenTab, "", "")
		if len(a.tabs().list) != 1 || a.tabs().list[0].kind != tabAdvanced {
			t.Fatalf("expected blank adv tab in A, got %+v", a.tabs().list)
		}
		advA := a.tabs().list[0]
		if len(a.srch.adv.results) != 0 {
			t.Fatalf("expected 0 results on blank advA, got %d", len(a.srch.adv.results))
		}

		b := a.openMainWindow(newWindowOptions{})
		b.openAdvancedIn(advOpenTab, "title:Quantum", store.ModeTitleCreatorYear)
		if len(b.tabs().list) != 1 || len(b.srch.adv.results) != 2 {
			t.Fatalf("expected 2 Quantum results in B, got tabs=%d results=%d", len(b.tabs().list), len(b.srch.adv.results))
		}
		advB := b.tabs().list[0]

		a.acceptTabDrop(tabDrag{tab: advB, from: b}, 0)

		if got := z11TabStripCountKind(a.tabs().list, tabAdvanced); got != 1 {
			t.Fatalf("expected 1 tabAdvanced in A, got %d", got)
		}
		if a.tabs().cur != advA {
			t.Fatalf("expected advA active in A, got %+v", a.tabs().cur)
		}
		if advA.adv == nil || len(advA.adv.Conds) == 0 || advA.adv.Conds[0].Val != "Quantum" {
			t.Fatalf("advA snapshot did not receive Quantum condition: %+v", advA.adv)
		}
		if len(a.srch.adv.results) != 2 {
			t.Fatalf("expected 2 Quantum results in A after transfer, got %d", len(a.srch.adv.results))
		}
		ttA := newV1Tester(t, a.rootView, 1240, 800)
		wp3bSettle(ttA, 4)
		if !ttA.HasText("Quantum Mechanics Primer") || !ttA.HasText("Quantum Electrodynamics") {
			t.Fatalf("A adv UI did not render transferred Quantum results: %v", ttA.Texts())
		}
		if z11TabStripCountKind(b.tabs().list, tabAdvanced) != 0 {
			t.Fatalf("advB was not detached from B: %+v", b.tabs().list)
		}
	})

	t.Run("menu_move_transfers_adv_conditions_and_results_to_background_blank_adv_tab", func(t *testing.T) {
		env := z11TabStripNewEnv(t)
		a := env.a
		a.openAdvancedIn(advOpenTab, "", "")
		advA := a.tabs().list[0]
		a.openTab(env.atts[0])
		tab0 := a.tabs().list[1]

		b := a.openMainWindow(newWindowOptions{})
		b.openAdvancedIn(advOpenTab, "title:Quantum", store.ModeTitleCreatorYear)
		if len(b.srch.adv.results) != 2 {
			t.Fatalf("expected 2 Quantum results in B, got %d", len(b.srch.adv.results))
		}
		advB := b.tabs().list[0]

		ttA := newV1Tester(t, a.rootView, 1240, 800)
		wp3bSettle(ttA, 3)
		ttB := newV1Tester(t, b.rootView, 1240, 800)
		wp3bSettle(ttB, 3)

		tabMenuOpen(t, ttB, advB.title)
		if err := ttB.Click("移到窗口"); err != nil {
			t.Fatalf("open 移到窗口 in B: %v", err)
		}
		wp3bSettle(ttB, 2)
		if err := ttB.Click(tab0.title); err != nil {
			t.Fatalf("click window A (%q) in B submenu: %v", tab0.title, err)
		}
		wp3bSettle(ttB, 3)
		wp3bSettle(ttA, 4)

		if got := z11TabStripCountKind(a.tabs().list, tabAdvanced); got != 1 {
			t.Fatalf("expected 1 tabAdvanced in A, got %d", got)
		}
		if a.tabs().cur != advA {
			t.Fatalf("expected advA active in A, got %+v", a.tabs().cur)
		}
		if advA.adv == nil || len(advA.adv.Conds) == 0 || advA.adv.Conds[0].Val != "Quantum" {
			t.Fatalf("advA snapshot did not receive Quantum condition via menu move: %+v", advA.adv)
		}
		if len(a.srch.adv.results) != 2 {
			t.Fatalf("expected 2 Quantum results in A after menu move, got %d", len(a.srch.adv.results))
		}
		if !ttA.HasText("Quantum Mechanics Primer") || !ttA.HasText("Quantum Electrodynamics") {
			t.Fatalf("A adv UI did not render transferred Quantum results after menu move: %v", ttA.Texts())
		}
	})
}
