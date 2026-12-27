package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/i18n"
	"gotero/internal/nreader"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/pdfreflow"
	"gotero/internal/platform"
	"gotero/internal/plugin"
	"gotero/internal/reader"
	"gotero/internal/store"
)

func z11ReaderOpenApp(t *testing.T, dbPath, cfgDir string, pdfBytes []byte, initFixture bool) (*App, []int64) {
	t.Helper()
	var st *store.Store
	var err error
	if initFixture {
		st = fixtureStore(t, dbPath, 2)
	} else {
		st, err = store.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = st.Close() })
	host, err := plugin.NewHost(filepath.Join(cfgDir, "plugins.toml"), filepath.Join(cfgDir, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Close() })
	a := &App{dir: cfgDir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.sig().nav.Set("lib")
	a.sig().sideW.Set(220)
	a.load()
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(pdfBytes), int64(len(pdfBytes)))
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { _ = doc.Close() })
		opts := nativeOptions{
			Key:         tab.key,
			Title:       tab.title,
			Author:      "Gabi",
			Store:       st,
			Notes:       st,
			NoteDB:      st,
			NoteHub:     a.noteHub(),
			LibraryID:   1,
			LibraryType: "user",
			App:         a,
			ThemePref:   st.Pref,
			ThemeSet:    st.SetPref,
			Pref:        st.Pref,
			PrefSet:     st.SetPref,
			ToolbarExtra: func() {
				a.biSegment(tab)
			},
		}
		return wp3bNewReader(t, doc, opts), nil
	}
	t.Cleanup(a.closeAllTabs)
	var ids []int64
	for i := 1; i <= 2; i++ {
		ids = append(ids, itemID(t, st, fmt.Sprintf("ATT%05d", i)))
	}
	return a, ids
}

func z11ReaderNewBiPDF(t *testing.T) []byte {
	t.Helper()
	return buildMultiPageBiPDF(t, [][]string{
		{"Zotero 11 Reading Mode", "First page paragraph with clear text for reflow layout and zoom verification."},
		{"Second Section", "Another paragraph on page two for persistence and scaling verification."},
	})
}

func z11ReaderReflowFromBytes(t *testing.T, pdfBytes []byte) (pdfreflow.Result, []string) {
	t.Helper()
	doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(pdfBytes), int64(len(pdfBytes)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = doc.Close() }()
	pages, err := pdfreflow.Extract(context.Background(), doc)
	if err != nil {
		t.Fatal(err)
	}
	res := pdfreflow.Build(pages)
	labels := make([]string, len(pages))
	for i, p := range pages {
		labels[i] = p.Label
	}
	return res, labels
}

func z11ReaderWaitBiReady(t *testing.T, a *App, tt *ui.Tester, d *biDoc) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainV1UI(a)
		tt.Frame()
		if d.flow != nil && d.flow.layoutReady() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("biDoc flow not ready: mode=%v flow=%v", d.mode, d.flow != nil)
}

func z11ReaderSeedPDFAnnot(t *testing.T, r *nativeReader, key, color, comment string) nreader.Annotation {
	t.Helper()
	rects := []pdfapi.Rect{{X0: 72, Y0: 200, X1: 360, Y1: 214}}
	a := nreader.Annotation{
		Key:       key,
		Type:      nreader.TypeHighlight,
		Page:      0,
		PageLabel: "1",
		Rects:     rects,
		Color:     color,
		Comment:   comment,
		SortIndex: nreader.SortIndex(0, 0, rects),
	}
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.annotRecordCreated(a.Key)
	r.active = a.Key
	return a
}

func TestZ11ReaderFlowZoom50To400Percent(t *testing.T) {
	t.Run("epub_and_snapshot_bounds_and_shortcuts", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			data []byte
			ct   string
		}{
			{"epub", longFlowEPUB(t), "application/epub+zip"},
			{"snapshot", sampleSnapshot(t), "text/html"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				store := newFlowTestStore()
				r := flowReaderFor(t, tc.data, tc.ct, store)
				r.setFontSize(float32(flowFontDef) * 4)
				if r.fontSize != 68 {
					t.Fatalf("%s 400%% fontSize = %v, want 68", tc.name, r.fontSize)
				}
				r.setFontSize(float32(flowFontDef) * 0.5)
				if r.fontSize != 8.5 {
					t.Fatalf("%s 50%% fontSize = %v, want 8.5", tc.name, r.fontSize)
				}

				tt := newV1Tester(t, r.view, 1100, 760)
				flowSettle(tt, 6)
				tt.Key(ui.Cmd, ui.Key0)
				flowSettle(tt, 3)
				if r.fontSize != flowFontDef {
					t.Fatalf("%s Cmd+0 fontSize = %v, want %v", tc.name, r.fontSize, flowFontDef)
				}
				r.setFontSize(67)
				flowSettle(tt, 2)
				tt.Key(ui.Cmd, ui.KeyEqual)
				flowSettle(tt, 3)
				if r.fontSize != 68 {
					t.Fatalf("%s Cmd+= at 67 fontSize = %v, want 68", tc.name, r.fontSize)
				}
				tt.Key(ui.Cmd, ui.KeyEqual)
				flowSettle(tt, 2)
				if r.fontSize != 68 {
					t.Fatalf("%s Cmd+= past 400%% fontSize = %v, want clamped 68", tc.name, r.fontSize)
				}
				r.setFontSize(9)
				flowSettle(tt, 2)
				tt.Key(ui.Cmd, ui.KeyMinus)
				flowSettle(tt, 3)
				if r.fontSize != 8.5 {
					t.Fatalf("%s Cmd+- at 9 fontSize = %v, want 8.5", tc.name, r.fontSize)
				}
			})
		}
	})

	t.Run("reading_mode_toolbar_zoom_and_dual_card_scaling", func(t *testing.T) {
		a := testApp(t)
		a.setBiPref(prefBiOn, "1")
		tab := &readerTab{key: "Z11ZOOM01", title: "zoom.pdf"}
		d := a.biDocFor(tab)
		res, labels := z11ReaderReflowFromBytes(t, z11ReaderNewBiPDF(t))
		d.mu.Lock()
		d.started = true
		d.ready = true
		d.mode = biModeRead
		d.res = res
		d.flowDoc = res.FlowDoc()
		d.labels = labels
		d.mu.Unlock()

		tt := newV1Tester(t, d.view, 1240, 720)
		z11ReaderWaitBiReady(t, a, tt, d)
		flowSettle(tt, 3)

		if !tt.HasText("100%") {
			t.Fatalf("Reading Mode toolbar missing 100%% zoom indicator: %v", tt.Texts())
		}
		for i := 0; i < 12; i++ {
			if err := tt.Click("放大"); err != nil {
				t.Fatalf("click 放大 step %d: %v", i, err)
			}
			flowSettle(tt, 2)
		}
		if d.flow.fontSize != 68 || !tt.HasText("400%") {
			t.Fatalf("Reading Mode max zoom: fontSize=%v texts=%v, want 68 and 400%%", d.flow.fontSize, tt.Texts())
		}

		d.mode = biModeDual
		d.sync()
		flowSettle(tt, 3)
		if got := d.effectiveFontSize(); got < 60 {
			t.Fatalf("Dual Mode effectiveFontSize at 400%% = %v, want >= 60", got)
		}
		d.mode = biModeRead
		d.sync()
		flowSettle(tt, 2)

		if err := tt.Click("重置缩放"); err != nil {
			t.Fatalf("click 重置缩放: %v", err)
		}
		flowSettle(tt, 2)
		if d.flow.fontSize != flowFontDef || !tt.HasText("100%") {
			t.Fatalf("after reset: fontSize=%v texts=%v", d.flow.fontSize, tt.Texts())
		}
		for i := 0; i < 8; i++ {
			if err := tt.Click("缩小"); err != nil {
				t.Fatalf("click 缩小 step %d: %v", i, err)
			}
			flowSettle(tt, 2)
		}
		if d.flow.fontSize != 8.5 || !tt.HasText("50%") {
			t.Fatalf("Reading Mode min zoom: fontSize=%v texts=%v, want 8.5 and 50%%", d.flow.fontSize, tt.Texts())
		}
	})
}

func TestZ11ReaderReadingModeAppearancePersistence(t *testing.T) {
	dbDir := t.TempDir()
	dbPath := filepath.Join(dbDir, "gotero.db")
	cfgDir := t.TempDir()
	pdfBytes := z11ReaderNewBiPDF(t)

	a, ids := z11ReaderOpenApp(t, dbPath, cfgDir, pdfBytes, true)
	tt := newV1Tester(t, a.rootView, 1240, 800)
	a.openTab(ids[0])
	wp3bSettle(tt, 8)

	if err := tt.Click("重排阅读"); err != nil {
		t.Fatalf("switch to reading mode: %v", err)
	}
	tab0 := a.tabs().cur
	if tab0 == nil || tab0.bi == nil {
		t.Fatal("expected biDoc on tab0")
	}
	z11ReaderWaitBiReady(t, a, tt, tab0.bi)

	f := tab0.bi.flow
	f.setFontSize(68)
	f.changeAppearance(func() {
		f.lineMode = 2
		f.setPref(prefFlowLine, "2")
		f.widthMode = 0
		f.setPref(prefFlowWidth, "0")
		f.justify = false
		f.setPref(prefFlowJustify, "0")
	})
	f.chooseTheme("sepia")
	tab0.bi.saveState()
	flowSettle(tt, 4)

	a.openTab(ids[1])
	wp3bSettle(tt, 5)
	a.selectTab(tab0)
	wp3bSettle(tt, 5)
	if tab0.bi.flow.fontSize != 68 || tab0.bi.flow.lineMode != 2 || tab0.bi.flow.widthMode != 0 || tab0.bi.flow.justify || tab0.bi.flow.themeID != "sepia" {
		t.Fatalf("after tab switch: font=%v line=%d width=%d justify=%v theme=%q",
			tab0.bi.flow.fontSize, tab0.bi.flow.lineMode, tab0.bi.flow.widthMode, tab0.bi.flow.justify, tab0.bi.flow.themeID)
	}

	a.closeTab(tab0)
	wp3bSettle(tt, 4)
	a.openTab(ids[0])
	wp3bSettle(tt, 6)
	reopened := a.tabs().cur
	if reopened == nil || reopened.bi == nil {
		t.Fatal("expected biDoc after reopen")
	}
	z11ReaderWaitBiReady(t, a, tt, reopened.bi)
	if reopened.bi.mode != biModeRead || reopened.bi.flow.fontSize != 68 || reopened.bi.flow.lineMode != 2 ||
		reopened.bi.flow.widthMode != 0 || reopened.bi.flow.justify || reopened.bi.flow.themeID != "sepia" {
		t.Fatalf("after reopen: mode=%v font=%v line=%d width=%d justify=%v theme=%q",
			reopened.bi.mode, reopened.bi.flow.fontSize, reopened.bi.flow.lineMode,
			reopened.bi.flow.widthMode, reopened.bi.flow.justify, reopened.bi.flow.themeID)
	}
	reopened.bi.saveState()
	a.closeAllTabs()

	a2, ids2 := z11ReaderOpenApp(t, dbPath, cfgDir, pdfBytes, false)
	tt2 := newV1Tester(t, a2.rootView, 1240, 800)
	a2.openTab(ids2[0])
	wp3bSettle(tt2, 6)
	restarted := a2.tabs().cur
	if restarted == nil || restarted.bi == nil {
		t.Fatal("expected biDoc after restart")
	}
	z11ReaderWaitBiReady(t, a2, tt2, restarted.bi)
	if restarted.bi.mode != biModeRead || restarted.bi.flow.fontSize != 68 || restarted.bi.flow.lineMode != 2 ||
		restarted.bi.flow.widthMode != 0 || restarted.bi.flow.justify || restarted.bi.flow.themeID != "sepia" {
		t.Fatalf("after restart: mode=%v font=%v line=%d width=%d justify=%v theme=%q",
			restarted.bi.mode, restarted.bi.flow.fontSize, restarted.bi.flow.lineMode,
			restarted.bi.flow.widthMode, restarted.bi.flow.justify, restarted.bi.flow.themeID)
	}

	restarted.bi.flow.setFontSize(8.5)
	restarted.bi.saveState()
	a2.closeAllTabs()

	a3, ids3 := z11ReaderOpenApp(t, dbPath, cfgDir, pdfBytes, false)
	tt3 := newV1Tester(t, a3.rootView, 1240, 800)
	a3.openTab(ids3[0])
	wp3bSettle(tt3, 6)
	restartedMin := a3.tabs().cur
	z11ReaderWaitBiReady(t, a3, tt3, restartedMin.bi)
	if restartedMin.bi.flow.fontSize != 8.5 {
		t.Fatalf("50%% zoom after restart = %v, want 8.5", restartedMin.bi.flow.fontSize)
	}

	t.Run("dark_theme_signal_sync", func(t *testing.T) {
		aDark := testApp(t)
		_ = aDark.st.SetPref(prefReaderDarkTheme, "dark")
		tab := &readerTab{key: "Z11DARK01", title: "dark.pdf"}
		d := aDark.biDocFor(tab)
		res, labels := z11ReaderReflowFromBytes(t, pdfBytes)
		d.mu.Lock()
		d.started = true
		d.ready = true
		d.mode = biModeRead
		d.res = res
		d.flowDoc = res.FlowDoc()
		d.labels = labels
		d.mu.Unlock()

		ttDark := newV1Tester(t, d.view, 1000, 600)
		ttDark.SetDark(true)
		z11ReaderWaitBiReady(t, aDark, ttDark, d)
		if !d.flow.sig().themeDark.Peek() || d.flow.sig().themeID.Peek() != "dark" {
			t.Fatalf("dark signals = (%v, %q), want (true, \"dark\")", d.flow.sig().themeDark.Peek(), d.flow.sig().themeID.Peek())
		}
	})
}

func TestZ11ReaderEditUndoRedoMenuAndI18n(t *testing.T) {
	t.Run("i18n_en_us_overlay", func(t *testing.T) {
		cat := i18n.CatalogFor(i18n.EnUS)
		for key, want := range map[string]string{
			"添加批注":   "Add Annotation",
			"修改批注":   "Modify Annotation",
			"删除批注":   "Delete Annotation",
			"合并批注":   "Merge Annotations",
			"撤销%s":   "Undo %s",
			"重做%s":   "Redo %s",
			"重做":     "Redo",
			"阅读模式缩放": "Reading mode zoom",
		} {
			if got := cat.T(key); got != want {
				t.Fatalf("en-US %q = %q, want %q", key, got, want)
			}
		}
	})

	t.Run("pdf_reader_edit_menu_and_windows_popover", func(t *testing.T) {
		needsAnnotCore(t)
		defer i18n.SetLocale(i18n.DefaultLocale)
		i18n.SetLocale(i18n.ZhCN)

		path := filepath.Join("..", "reader", "testdata", "en.pdf")
		if _, err := os.Stat(path); err != nil {
			t.Skip("missing test pdf")
		}
		pdfBytes, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		dbPath := filepath.Join(t.TempDir(), "gotero.db")
		a, ids := z11ReaderOpenApp(t, dbPath, t.TempDir(), pdfBytes, true)
		a.menuOS = platform.Windows
		a.setWinMenuFn = func(*mygo.Menu) {}
		a.menu()

		tt := newV1Tester(t, a.winChromeTestView, 1400, 800)
		a.openTab(ids[0])
		wp3bSettle(tt, 8)
		r := a.activeReader()
		if r == nil {
			t.Fatal("expected activeReader")
		}
		r.relayout(r.viewW)

		edit0 := a.editMenuItems()
		if edit0[0].Role != mygo.RoleUndo || edit0[1].Role != mygo.RoleRedo {
			t.Fatalf("without history expected RoleUndo/RoleRedo, got %+v / %+v", edit0[0], edit0[1])
		}

		seed := z11ReaderSeedPDFAnnot(t, r, "Z11ANN01", "#ff6666", "初始")
		editAdd := a.editMenuItems()
		if editAdd[0].Label != "撤销添加批注" || editAdd[0].Disabled {
			t.Fatalf("after add undo item = %+v, want enabled 撤销添加批注", editAdd[0])
		}
		if editAdd[1].Label != "重做" || !editAdd[1].Disabled {
			t.Fatalf("after add redo item = %+v, want disabled 重做", editAdd[1])
		}

		i18n.SetLocale(i18n.EnUS)
		editAddEn := a.editMenuItems()
		if editAddEn[0].Label != "Undo Add Annotation" || editAddEn[1].Label != "Redo" {
			t.Fatalf("en-US after add = (%q, %q)", editAddEn[0].Label, editAddEn[1].Label)
		}
		i18n.SetLocale(i18n.ZhCN)

		r.setComment(seed.Key, "已修改")
		editMod := a.editMenuItems()
		if editMod[0].Label != "撤销修改批注" || editMod[0].Disabled {
			t.Fatalf("after modify undo item = %+v, want enabled 撤销修改批注", editMod[0])
		}

		if !r.deleteAnnotation(seed.Key) {
			t.Fatal("deleteAnnotation failed")
		}
		editDel := a.editMenuItems()
		if editDel[0].Label != "撤销删除批注" || editDel[0].Disabled {
			t.Fatalf("after delete undo item = %+v, want enabled 撤销删除批注", editDel[0])
		}

		editDel[0].Click(editDel[0], a.win)
		if len(r.annots) != 1 || r.annots[0].Comment != "已修改" {
			t.Fatalf("after undo click annots = %+v", r.annots)
		}
		editAfterUndo := a.editMenuItems()
		if editAfterUndo[0].Label != "撤销修改批注" || editAfterUndo[0].Disabled {
			t.Fatalf("after undo click undo item = %+v", editAfterUndo[0])
		}
		if editAfterUndo[1].Label != "重做删除批注" || editAfterUndo[1].Disabled {
			t.Fatalf("after undo click redo item = %+v", editAfterUndo[1])
		}

		if err := tt.Click("编辑"); err != nil {
			t.Fatalf("click 编辑 menu: %v", err)
		}
		stepFrames(tt, 3)
		if !tt.HasText("撤销修改批注") || !tt.HasText("重做删除批注") {
			t.Fatalf("Windows 编辑 popover missing dynamic Undo/Redo labels: %v", tt.Texts())
		}
		if err := tt.Click("重做删除批注"); err != nil {
			t.Fatalf("click 重做删除批注 in popover: %v", err)
		}
		stepFrames(tt, 3)
		if len(r.annots) != 0 {
			t.Fatalf("after popover redo delete annots = %+v, want empty", r.annots)
		}

		r.commentFocus = true
		editTyping := a.editMenuItems()
		if editTyping[0].Role != mygo.RoleUndo || editTyping[1].Role != mygo.RoleRedo {
			t.Fatalf("while typing expected RoleUndo/RoleRedo, got %+v / %+v", editTyping[0], editTyping[1])
		}
		r.commentFocus = false

		a.selectTab(nil)
		editLib := a.editMenuItems()
		if editLib[0].Role != mygo.RoleUndo || editLib[1].Role != mygo.RoleRedo {
			t.Fatalf("in library view expected RoleUndo/RoleRedo, got %+v / %+v", editLib[0], editLib[1])
		}

		a.selectTab(a.tabs().list[0])
		r.annotHist = annotHistory{}
		editEmpty := a.editMenuItems()
		if editEmpty[0].Role != mygo.RoleUndo || editEmpty[1].Role != mygo.RoleRedo {
			t.Fatalf("after clearing undo/redo stacks expected RoleUndo/RoleRedo, got %+v / %+v", editEmpty[0], editEmpty[1])
		}
	})

	t.Run("flow_reader_edit_menu_undo_redo", func(t *testing.T) {
		defer i18n.SetLocale(i18n.DefaultLocale)
		i18n.SetLocale(i18n.ZhCN)

		a := flowTestApp(t)
		data := longFlowEPUB(t)
		dir := t.TempDir()
		path := filepath.Join(dir, "book.epub")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		mem := reader.NewMemoryAnnotations()
		f, err := newFlowReader(flowOptions{
			Key:         "Z11FLOW1",
			Title:       "book",
			ContentType: "application/epub+zip",
			Store:       mem,
			ViewState:   mem,
			Pref:        a.st.Pref,
			PrefSet:     a.st.SetPref,
			LibraryID:   1,
			LibraryType: "user",
			Author:      "Gabi",
			App:         a,
			Open: func() (io.ReadSeekCloser, error) {
				return os.Open(path)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(f.close)
		tab := &readerTab{att: 99, key: "Z11FLOW1", title: "book", flow: f}
		a.tabs().list = append(a.tabs().list, tab)
		a.tabs().cur = tab

		parts := []flowSelPart{{Block: 1, DocStart: f.blocks()[1].Start, DocEnd: f.blocks()[1].Start + 10}}
		if !f.createAnnotation("highlight", "#ff6666", parts, false) {
			t.Fatal("flow createAnnotation failed")
		}
		if len(f.annots) != 1 {
			t.Fatalf("flow annots = %d", len(f.annots))
		}
		key := f.annots[0].Key
		if edit := a.editMenuItems(); edit[0].Label != "撤销添加批注" {
			t.Fatalf("flow after add undo label = %q", edit[0].Label)
		}
		if !f.setAnnotComment(key, "flow note") {
			t.Fatal("flow setAnnotComment failed")
		}
		if edit := a.editMenuItems(); edit[0].Label != "撤销修改批注" {
			t.Fatalf("flow after modify undo label = %q", edit[0].Label)
		}
		if n := f.deleteAnnots([]string{key}); n != 1 {
			t.Fatalf("flow deleteAnnots = %d", n)
		}
		editDel := a.editMenuItems()
		if editDel[0].Label != "撤销删除批注" {
			t.Fatalf("flow after delete undo label = %q", editDel[0].Label)
		}
		editDel[0].Click(editDel[0], nil)
		if len(f.annots) != 1 || f.annots[0].Comment != "flow note" {
			t.Fatalf("flow after undo delete = %+v", f.annots)
		}
		editRedo := a.editMenuItems()
		if editRedo[1].Label != "重做删除批注" || editRedo[1].Disabled {
			t.Fatalf("flow redo item = %+v", editRedo[1])
		}
		editRedo[1].Click(editRedo[1], nil)
		if len(f.annots) != 0 {
			t.Fatalf("flow after redo delete = %+v", f.annots)
		}
		if !strings.Contains(f.status, "已重做") {
			t.Fatalf("flow status = %q", f.status)
		}
	})
}

func TestZ11ReaderTypingGuardsEditMenuUndo(t *testing.T) {
	t.Run("pdf_find_and_comment_focus_restore_role_undo_and_block_custom_click", func(t *testing.T) {
		needsAnnotCore(t)
		defer i18n.SetLocale(i18n.DefaultLocale)
		i18n.SetLocale(i18n.ZhCN)

		path := filepath.Join("..", "reader", "testdata", "en.pdf")
		if _, err := os.Stat(path); err != nil {
			t.Skip("missing test pdf")
		}
		pdfBytes, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		dbPath := filepath.Join(t.TempDir(), "gotero.db")
		a, ids := z11ReaderOpenApp(t, dbPath, t.TempDir(), pdfBytes, true)
		a.menuOS = platform.Darwin
		var appMenu *mygo.Menu
		a.setAppMenuFn = func(m *mygo.Menu) { appMenu = m }
		a.menu()

		tt := newV1Tester(t, a.rootView, 1400, 800)
		a.openTab(ids[0])
		wp3bSettle(tt, 8)
		r := a.activeReader()
		if r == nil {
			t.Fatal("expected activeReader")
		}
		r.relayout(r.viewW)

		seed := z11ReaderSeedPDFAnnot(t, r, "Z11TYP01", "#ff6666", "")
		wp3bSettle(tt, 2)

		customUndo := a.menuBar.ItemByID("edit-menu-undo")
		if customUndo == nil || customUndo.Label != "撤销添加批注" || customUndo.Role != "" || customUndo.Click == nil {
			t.Fatalf("mounted a.menuBar undo after highlight = %+v, want custom 撤销添加批注", customUndo)
		}
		if appMenu == nil || appMenu.ItemByID("edit-menu-undo").Label != "撤销添加批注" {
			t.Fatalf("attached appMenu undo not synced: %+v", appMenu)
		}

		r.setFindOpen(true)
		r.changed()
		wp3bSettle(tt, 4)
		tt.Type("hello")
		wp3bSettle(tt, 2)

		if !r.isReaderTyping() {
			t.Fatal("expected isReaderTyping true while PDF find input is focused")
		}
		findUndo := a.menuBar.ItemByID("edit-menu-undo")
		if findUndo == nil || findUndo.Role != mygo.RoleUndo || findUndo.Click != nil {
			t.Fatalf("mounted a.menuBar undo while typing in find box = %+v, want RoleUndo", findUndo)
		}
		if appMenu.ItemByID("edit-menu-undo").Role != mygo.RoleUndo {
			t.Fatalf("attached appMenu undo while typing = %+v, want RoleUndo", appMenu.ItemByID("edit-menu-undo"))
		}

		customUndo.Click(customUndo, a.win)
		if len(r.annots) != 1 {
			t.Fatalf("stale custom Undo Click deleted annotation while typing: annots=%d", len(r.annots))
		}
		tt.Key(ui.Cmd, ui.KeyZ)
		wp3bSettle(tt, 2)
		if len(r.annots) != 1 {
			t.Fatalf("Cmd+Z deleted annotation while typing in find box: annots=%d", len(r.annots))
		}

		r.closeFindBar()
		r.changed()
		wp3bSettle(tt, 4)
		restoredUndo := a.menuBar.ItemByID("edit-menu-undo")
		if restoredUndo == nil || restoredUndo.Label != "撤销添加批注" || restoredUndo.Role != "" {
			t.Fatalf("mounted a.menuBar undo after leaving find box = %+v, want 撤销添加批注", restoredUndo)
		}

		r.beginComment(seed.Key)
		r.changed()
		wp3bSettle(tt, 4)
		tt.Type("draft comment")
		wp3bSettle(tt, 2)

		commentUndo := a.menuBar.ItemByID("edit-menu-undo")
		if commentUndo == nil || commentUndo.Role != mygo.RoleUndo || commentUndo.Click != nil {
			t.Fatalf("mounted a.menuBar undo while typing comment = %+v, want RoleUndo", commentUndo)
		}
		restoredUndo.Click(restoredUndo, a.win)
		if len(r.annots) != 1 {
			t.Fatalf("stale custom Undo Click deleted annotation while typing comment: annots=%d", len(r.annots))
		}
		tt.Key(ui.Cmd, ui.KeyZ)
		wp3bSettle(tt, 2)
		if len(r.annots) != 1 {
			t.Fatalf("Cmd+Z deleted annotation while typing comment: annots=%d", len(r.annots))
		}
	})

	t.Run("flow_reader_find_focus_restores_role_undo_and_blocks_custom_click", func(t *testing.T) {
		defer i18n.SetLocale(i18n.DefaultLocale)
		i18n.SetLocale(i18n.ZhCN)

		a := flowTestApp(t)
		a.menuOS = platform.Darwin
		var appMenu *mygo.Menu
		a.setAppMenuFn = func(m *mygo.Menu) { appMenu = m }
		a.menu()

		data := longFlowEPUB(t)
		dir := t.TempDir()
		path := filepath.Join(dir, "book.epub")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		mem := reader.NewMemoryAnnotations()
		f, err := newFlowReader(flowOptions{
			Key:         "Z11FLTYP",
			Title:       "book",
			ContentType: "application/epub+zip",
			Store:       mem,
			ViewState:   mem,
			Pref:        a.st.Pref,
			PrefSet:     a.st.SetPref,
			LibraryID:   1,
			LibraryType: "user",
			Author:      "Gabi",
			App:         a,
			Open: func() (io.ReadSeekCloser, error) {
				return os.Open(path)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(f.close)
		tab := &readerTab{att: 101, key: "Z11FLTYP", title: "book", flow: f}
		a.tabs().list = append(a.tabs().list, tab)
		a.tabs().cur = tab

		tt := newV1Tester(t, a.rootView, 1240, 800)
		flowSettle(tt, 8)

		parts := []flowSelPart{{Block: 1, DocStart: f.blocks()[1].Start, DocEnd: f.blocks()[1].Start + 10}}
		if !f.createAnnotation("highlight", "#ff6666", parts, false) {
			t.Fatal("flow createAnnotation failed")
		}
		flowSettle(tt, 3)

		customUndo := a.menuBar.ItemByID("edit-menu-undo")
		if customUndo == nil || customUndo.Label != "撤销添加批注" || customUndo.Role != "" || customUndo.Click == nil {
			t.Fatalf("mounted a.menuBar undo after flow highlight = %+v, want custom 撤销添加批注", customUndo)
		}

		if err := tt.Click("在全书里查找"); err != nil {
			t.Fatalf("click flow search field: %v", err)
		}
		flowSettle(tt, 3)
		tt.Type("trincheras")
		flowSettle(tt, 2)

		if !f.isTyping() {
			t.Fatal("expected flow isTyping true while search field focused")
		}
		findUndo := a.menuBar.ItemByID("edit-menu-undo")
		if findUndo == nil || findUndo.Role != mygo.RoleUndo || findUndo.Click != nil {
			t.Fatalf("mounted a.menuBar undo while typing in flow search = %+v, want RoleUndo", findUndo)
		}
		if appMenu.ItemByID("edit-menu-undo").Role != mygo.RoleUndo {
			t.Fatalf("attached appMenu undo while typing in flow search = %+v", appMenu.ItemByID("edit-menu-undo"))
		}

		customUndo.Click(customUndo, a.win)
		if len(f.annots) != 1 {
			t.Fatalf("stale custom Undo Click deleted flow annotation while typing: annots=%d", len(f.annots))
		}
		tt.Key(ui.Cmd, ui.KeyZ)
		flowSettle(tt, 2)
		if len(f.annots) != 1 {
			t.Fatalf("Cmd+Z deleted flow annotation while typing in search: annots=%d", len(f.annots))
		}
	})

	t.Run("epub_switch_to_library_and_back_keeps_find_focus_guard", func(t *testing.T) {
		defer i18n.SetLocale(i18n.DefaultLocale)
		i18n.SetLocale(i18n.ZhCN)

		a := flowTestApp(t)
		a.menuOS = platform.Darwin
		var appMenu *mygo.Menu
		a.setAppMenuFn = func(m *mygo.Menu) { appMenu = m }
		a.menu()

		data := longFlowEPUB(t)
		dir := t.TempDir()
		path := filepath.Join(dir, "book-reopen.epub")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		mem := reader.NewMemoryAnnotations()
		f, err := newFlowReader(flowOptions{
			Key:         "Z11FLRSW",
			Title:       "book",
			ContentType: "application/epub+zip",
			Store:       mem,
			ViewState:   mem,
			Pref:        a.st.Pref,
			PrefSet:     a.st.SetPref,
			LibraryID:   1,
			LibraryType: "user",
			Author:      "Gabi",
			App:         a,
			Open: func() (io.ReadSeekCloser, error) {
				return os.Open(path)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(f.close)
		tab := &readerTab{att: 102, key: "Z11FLRSW", title: "book", flow: f}
		a.tabs().list = append(a.tabs().list, tab)
		a.tabs().cur = tab

		tt := newV1Tester(t, a.rootView, 1240, 800)
		flowSettle(tt, 6)

		a.selectTab(nil)
		flowSettle(tt, 4)
		a.selectTab(tab)
		flowSettle(tt, 6)

		parts := []flowSelPart{{Block: 1, DocStart: f.blocks()[1].Start, DocEnd: f.blocks()[1].Start + 10}}
		if !f.createAnnotation("highlight", "#ff6666", parts, false) {
			t.Fatal("flow createAnnotation failed")
		}
		flowSettle(tt, 3)

		customUndo := a.menuBar.ItemByID("edit-menu-undo")
		if customUndo == nil || customUndo.Label != "撤销添加批注" || customUndo.Role != "" {
			t.Fatalf("mounted a.menuBar undo after switch back & highlight = %+v, want 撤销添加批注", customUndo)
		}

		if err := tt.Click("在全书里查找"); err != nil {
			t.Fatalf("click flow search field after switch back: %v", err)
		}
		flowSettle(tt, 3)
		tt.Type("trincheras")
		flowSettle(tt, 2)

		findUndo := a.menuBar.ItemByID("edit-menu-undo")
		if findUndo == nil || findUndo.Role != mygo.RoleUndo || findUndo.Click != nil {
			t.Fatalf("mounted a.menuBar undo after EPUB switch-back typing = %+v, want RoleUndo", findUndo)
		}
		if appMenu.ItemByID("edit-menu-undo").Role != mygo.RoleUndo {
			t.Fatalf("attached appMenu undo after EPUB switch-back typing = %+v, want RoleUndo", appMenu.ItemByID("edit-menu-undo"))
		}
		if len(f.annots) != 1 {
			t.Fatalf("annots = %d, want 1", len(f.annots))
		}
	})

	t.Run("pdf_ai_input_and_sidebar_filter_focus_restore_role_undo", func(t *testing.T) {
		needsAnnotCore(t)
		defer i18n.SetLocale(i18n.DefaultLocale)
		i18n.SetLocale(i18n.ZhCN)

		path := filepath.Join("..", "reader", "testdata", "en.pdf")
		if _, err := os.Stat(path); err != nil {
			t.Skip("missing test pdf")
		}
		pdfBytes, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		dbPath := filepath.Join(t.TempDir(), "gotero.db")
		a, ids := z11ReaderOpenApp(t, dbPath, t.TempDir(), pdfBytes, true)
		_ = a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{
			{ID: "t", Name: "测试服务", BaseURL: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"gpt-test"}},
		}))
		_ = a.st.SetPref(aichat.PrefDefault, "t/gpt-test")
		a.menuOS = platform.Darwin
		var appMenu *mygo.Menu
		a.setAppMenuFn = func(m *mygo.Menu) { appMenu = m }
		a.menu()

		tt := newV1Tester(t, a.rootView, 1400, 800)
		a.openTab(ids[0])
		wp3bSettle(tt, 8)
		r := a.activeReader()
		if r == nil {
			t.Fatal("expected activeReader")
		}
		r.relayout(r.viewW)

		z11ReaderSeedPDFAnnot(t, r, "Z11AI01", "#ff6666", "")
		wp3bSettle(tt, 2)

		customUndo := a.menuBar.ItemByID("edit-menu-undo")
		if customUndo == nil || customUndo.Label != "撤销添加批注" || customUndo.Role != "" {
			t.Fatalf("mounted a.menuBar undo after highlight = %+v, want 撤销添加批注", customUndo)
		}

		if err := tt.Click("AI 问答"); err != nil {
			t.Fatalf("click AI 问答: %v", err)
		}
		wp3bSettle(tt, 4)
		if err := tt.Focus("提问"); err != nil {
			t.Fatalf("focus AI 提问 input: %v", err)
		}
		wp3bSettle(tt, 2)

		aiFocusUndo := a.menuBar.ItemByID("edit-menu-undo")
		if aiFocusUndo == nil || aiFocusUndo.Role != mygo.RoleUndo || aiFocusUndo.Click != nil {
			t.Fatalf("mounted a.menuBar undo upon focusing AI input = %+v, want RoleUndo", aiFocusUndo)
		}
		tt.Type("summarize")
		wp3bSettle(tt, 2)

		aiUndo := a.menuBar.ItemByID("edit-menu-undo")
		if aiUndo == nil || aiUndo.Role != mygo.RoleUndo || aiUndo.Click != nil {
			t.Fatalf("mounted a.menuBar undo while typing in AI input = %+v, want RoleUndo", aiUndo)
		}
		if appMenu.ItemByID("edit-menu-undo").Role != mygo.RoleUndo {
			t.Fatalf("attached appMenu undo while typing in AI input = %+v, want RoleUndo", appMenu.ItemByID("edit-menu-undo"))
		}

		if err := tt.Focus("搜索批注"); err != nil {
			t.Fatalf("focus 搜索批注: %v", err)
		}
		wp3bSettle(tt, 2)

		filterFocusUndo := a.menuBar.ItemByID("edit-menu-undo")
		if filterFocusUndo == nil || filterFocusUndo.Role != mygo.RoleUndo || filterFocusUndo.Click != nil {
			t.Fatalf("mounted a.menuBar undo upon focusing sidebar filter = %+v, want RoleUndo", filterFocusUndo)
		}
		tt.Type("filter")
		wp3bSettle(tt, 2)

		filterUndo := a.menuBar.ItemByID("edit-menu-undo")
		if filterUndo == nil || filterUndo.Role != mygo.RoleUndo || filterUndo.Click != nil {
			t.Fatalf("mounted a.menuBar undo while typing in sidebar filter = %+v, want RoleUndo", filterUndo)
		}
	})
}
