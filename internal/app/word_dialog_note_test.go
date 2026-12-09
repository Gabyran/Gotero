package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
)

func seedWordNoteTestApp(t *testing.T) (a *App, standaloneID, childID int64) {
	t.Helper()
	a = prefsTestApp(t)
	ctx := context.Background()
	saved, err := a.st.SaveItems(ctx, 1, []connector.ItemData{{
		ItemType: "book",
		Title:    "Attention Is All You Need",
	}})
	if err != nil {
		t.Fatalf("SaveItems: %v", err)
	}
	parentID, err := a.st.ItemIDByKey(1, saved[0].Key)
	if err != nil || parentID == 0 {
		t.Fatalf("ItemIDByKey: %d %v", parentID, err)
	}
	childHTML := `<div data-schema-version="9"><h1>Encoder Architecture</h1><p>Multi-head self-attention equations and scaling factor.</p></div>`
	childID, err = a.st.NewNoteWithHTML(parentID, 0, childHTML)
	if err != nil {
		t.Fatalf("NewNoteWithHTML child: %v", err)
	}
	standaloneHTML := `<div data-schema-version="9"><h1>Methodology Notes</h1><p>Bayesian inference summary <span class="citation" data-citation="%7B%22citationItems%22%3A%5B%7B%22uris%22%3A%5B%22http%3A%2F%2Fzotero.org%2Fusers%2F1%2Fitems%2FAAA%22%5D%7D%5D%2C%22properties%22%3A%7B%7D%7D">(<span class="citation-item">Gelman, 2013</span>)</span> for experiments.</p></div>`
	standaloneID, err = a.st.NewNoteWithHTML(0, 0, standaloneHTML)
	if err != nil {
		t.Fatalf("NewNoteWithHTML standalone: %v", err)
	}
	return a, standaloneID, childID
}

func TestWordNoteSearchIncludesStandaloneAndChildNotes(t *testing.T) {
	a, standaloneID, childID := seedWordNoteTestApp(t)

	all := a.wordNoteSearch("")
	if len(all) != 2 {
		t.Fatalf("all notes = %d, want 2: %+v", len(all), all)
	}
	byID := map[int64]wordNoteRow{}
	for _, r := range all {
		byID[r.id] = r
	}
	if sRow, ok := byID[standaloneID]; !ok || sRow.title != "Methodology Notes" || sRow.parentTitle != "" || sRow.snippet == "" {
		t.Fatalf("standalone row = %+v", sRow)
	}
	if cRow, ok := byID[childID]; !ok || cRow.title != "Encoder Architecture" || cRow.parentTitle != "Attention Is All You Need" || cRow.snippet == "" {
		t.Fatalf("child row = %+v", cRow)
	}

	byBody := a.wordNoteSearch("Bayesian")
	if len(byBody) != 1 || byBody[0].id != standaloneID {
		t.Fatalf("search body = %+v, want standalone %d", byBody, standaloneID)
	}
	byChildBody := a.wordNoteSearch("self-attention")
	if len(byChildBody) != 1 || byChildBody[0].id != childID {
		t.Fatalf("search child body = %+v, want child %d", byChildBody, childID)
	}
	byParent := a.wordNoteSearch("Attention")
	if len(byParent) != 1 || byParent[0].id != childID {
		t.Fatalf("search parent = %+v, want child %d", byParent, childID)
	}

	html, err := a.wordNoteContent(context.Background(), standaloneID)
	if err != nil || html == "" {
		t.Fatalf("wordNoteContent = %q, %v", html, err)
	}
}

func TestWordNoteDialogSearchSelectAndCancelUI(t *testing.T) {
	a, standaloneID, childID := seedWordNoteTestApp(t)

	d := newWordNoteDialog(a)
	d.setRows(a.wordNoteSearch(""))
	var seenTheme *ui.Theme
	tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 640, 420)
	tt.Frame()

	for _, want := range []string{
		"插入笔记",
		"Methodology Notes",
		"Encoder Architecture",
		"Attention Is All You Need",
		"独立笔记",
		"取消",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing note dialog text %q: %v", want, tt.Texts())
		}
	}

	tt.Type("Bayesian")
	a.imp.wg.Wait()
	drainV1UI(a)
	tt.Frame()

	if !tt.HasText("Methodology Notes") {
		t.Fatalf("expected Methodology Notes in filtered list: %v", tt.Texts())
	}
	if tt.HasText("Encoder Architecture") {
		t.Fatalf("did not expect Encoder Architecture after filtering: %v", tt.Texts())
	}

	d2 := newWordNoteDialog(a)
	d2.setRows([]wordNoteRow{
		{id: standaloneID, title: "Methodology Notes", snippet: "Bayesian inference summary"},
		{id: childID, title: "Encoder Architecture", snippet: "Multi-head self-attention", parentTitle: "Attention Is All You Need"},
	})
	tt2 := newV1Tester(t, wordDlgThemeView(a, d2.view, &seenTheme), 640, 420)
	tt2.Frame()

	if err := tt2.Click("Encoder Architecture"); err != nil {
		t.Fatalf("click child note: %v", err)
	}
	tt2.Frame()
	if d2.sel.Peek() != childID {
		t.Fatalf("sel = %d, want %d", d2.sel.Peek(), childID)
	}
	tt2.Key(0, ui.KeyUp)
	tt2.Frame()
	if d2.sel.Peek() != standaloneID {
		t.Fatalf("sel after KeyUp = %d, want %d", d2.sel.Peek(), standaloneID)
	}
	tt2.Key(0, ui.KeyDown)
	tt2.Frame()
	if d2.sel.Peek() != childID {
		t.Fatalf("sel after KeyDown = %d, want %d", d2.sel.Peek(), childID)
	}
	tt2.Key(0, ui.KeyEnter)
	tt2.Frame()

	res := <-d2.done
	if !res.ok || res.noteID != childID {
		t.Fatalf("confirm result = %+v, want ok=true noteID=%d", res, childID)
	}

	d3 := newWordNoteDialog(a)
	d3.setRows([]wordNoteRow{{id: standaloneID, title: "Methodology Notes", snippet: "Bayesian inference summary"}})
	tt3 := newV1Tester(t, wordDlgThemeView(a, d3.view, &seenTheme), 640, 420)
	tt3.Frame()
	tt3.Key(0, ui.KeyEscape)
	tt3.Frame()
	if res3 := <-d3.done; res3.ok || res3.noteID != 0 {
		t.Fatalf("escape result = %+v, want cancelled", res3)
	}

	d4 := newWordNoteDialog(a)
	d4.setRows([]wordNoteRow{{id: standaloneID, title: "Methodology Notes", snippet: "Bayesian inference summary"}})
	tt4 := newV1Tester(t, wordDlgThemeView(a, d4.view, &seenTheme), 640, 420)
	tt4.Frame()
	if err := tt4.Click("取消"); err != nil {
		t.Fatalf("click cancel: %v", err)
	}
	tt4.Frame()
	if res4 := <-d4.done; res4.ok || res4.noteID != 0 {
		t.Fatalf("cancel click result = %+v, want cancelled", res4)
	}
}

func TestWordNoteDialogEnUSNoHan(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a := prefsTestApp(t)
	d := newWordNoteDialog(a)
	d.setRows([]wordNoteRow{
		{id: 1, title: "Methodology Notes", snippet: "Bayesian inference summary"},
		{id: 2, title: "Encoder Architecture", snippet: "Self-attention", parentTitle: "Attention Is All You Need"},
	})
	tt := newV1Tester(t, a.wordDlgRoot(d.view), 640, 420)
	tt.Frame()

	for _, s := range tt.Texts() {
		for _, r := range s {
			if r >= 0x4e00 && r <= 0x9fff {
				t.Fatalf("unexpected Han character in en-US: %q", s)
			}
		}
	}
	for _, want := range []string{"Insert Note", "Standalone Note", "Cancel"} {
		if !tt.HasText(want) {
			t.Fatalf("missing English text %q: %v", want, tt.Texts())
		}
	}
}
