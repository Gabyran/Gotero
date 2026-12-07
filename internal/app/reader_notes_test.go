package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/reader"
	"gotero/internal/sync"
)

func TestCitationPreview(t *testing.T) {
	year := map[string]any{"date-parts": []any{[]any{"2016"}}}
	one := []any{map[string]any{"family": "Arriaga", "given": "Elvira"}}
	two := []any{map[string]any{"family": "Berrío"}, map[string]any{"family": "Varela"}}
	cjk := []any{map[string]any{"family": "王"}, map[string]any{"family": "李"}}
	three := []any{map[string]any{"family": "Berrío"}, map[string]any{"family": "Varela"}, map[string]any{"family": "Mistral"}}
	cases := []struct {
		data    map[string]any
		locator string
		want    string
	}{
		{map[string]any{"author": one, "issued": year}, "91", "Arriaga, 2016, p. 91"},
		{map[string]any{"author": one, "issued": year}, "91-102", "Arriaga, 2016, pp. 91-102"},
		{map[string]any{"author": two}, "3", "Berrío 和 Varela, p. 3"},
		{map[string]any{"author": cjk, "issued": year}, "", "王和李, 2016"},
		{map[string]any{"author": three, "issued": year}, "1", "Berrío 等, 2016, p. 1"},
		{map[string]any{"title": "Piedra de sol"}, "1", "“Piedra de sol”, p. 1"},
	}
	for _, c := range cases {
		if got := citationPreview(c.data, c.locator); got != c.want {
			t.Errorf("citationPreview = %q, want %q", got, c.want)
		}
	}
}

func testCitation() *noteCitation {
	return &noteCitation{
		AttachmentURI: "http://zotero.org/users/1/items/ATTKEY01",
		ParentURI:     "http://zotero.org/users/1/items/PARKEY01",
		ItemData: map[string]any{
			"id":     "PARKEY01",
			"type":   "book",
			"title":  "La luz",
			"author": []any{map[string]any{"family": "Arriaga", "given": "Elvira"}},
			"issued": map[string]any{"date-parts": []any{[]any{"2016"}}},
		},
	}
}

func TestAnnotationParagraphZoteroFormat(t *testing.T) {
	a := noteAnnotation{
		Key:       "ANNKEY01",
		Type:      "highlight",
		Text:      "luz & <sombra>\nfin",
		Comment:   "ver nota",
		Color:     "#ffd400",
		PageLabel: "91",
		Position:  `{ "pageIndex": 90, "rects": [[1, 2, 3, 4]] }`,
	}
	stored := `{"attachmentURI":"http://zotero.org/users/1/items/ATTKEY01","annotationKey":"ANNKEY01","color":"#ffd400","pageLabel":"91","position":{"pageIndex":90,"rects":[[1,2,3,4]]},"citationItem":{"uris":["http://zotero.org/users/1/items/PARKEY01"],"locator":"91"}}`
	citation := `{"citationItems":[{"uris":["http://zotero.org/users/1/items/PARKEY01"],"locator":"91"}],"properties":{}}`
	want := `<p><span class="highlight" data-annotation="` + uriComponent(stored) + `">“luz &amp; &lt;sombra&gt;<br>fin”</span> ` +
		`<span class="citation" data-citation="` + uriComponent(citation) + `">(<span class="citation-item">Arriaga, 2016, p. 91</span>)</span> ver nota</p>`
	if got := annotationParagraph(a, testCitation()); got != want {
		t.Fatalf("paragraph\n got %s\nwant %s", got, want)
	}

	a.Type, a.Comment = "underline", ""
	got := annotationParagraph(a, testCitation())
	if !strings.HasPrefix(got, `<p><span class="underline" data-annotation="`) || !strings.HasSuffix(got, `p. 91</span>)</span></p>`) {
		t.Fatalf("underline paragraph = %s", got)
	}

	note := noteAnnotation{Key: "ANNKEY02", Type: "note", Comment: "solo comentario", PageLabel: "3", Position: `{"pageIndex":2,"rects":[[0,0,1,1]]}`}
	got = annotationParagraph(note, testCitation())
	if !strings.HasPrefix(got, `<p><span class="citation" data-citation="`) || !strings.HasSuffix(got, `p. 3</span>)</span> solo comentario</p>`) {
		t.Fatalf("note paragraph = %s", got)
	}
	if got := annotationParagraph(noteAnnotation{Type: "ink", Comment: "x"}, nil); got != "" {
		t.Fatalf("ink paragraph = %s", got)
	}
}

func TestNewNoteHTMLAndAppend(t *testing.T) {
	cit := testCitation()
	item := citationItemJSON(*cit)
	wantItem := `{"uris":["http://zotero.org/users/1/items/PARKEY01"],"itemData":{"id":"http://zotero.org/users/1/items/PARKEY01","type":"book","author":[{"family":"Arriaga","given":"Elvira"}],"issued":{"date-parts":[["2016"]]},"title":"La luz"}}`
	if item != wantItem {
		t.Fatalf("citation item\n got %s\nwant %s", item, wantItem)
	}
	html := newNoteHTML("<p>uno</p>\n", []string{item})
	want := `<div data-citation-items="` + uriComponent("["+wantItem+"]") + `" data-schema-version="9"><p>uno</p>` + "\n" + `</div>`
	if html != want {
		t.Fatalf("new note\n got %s\nwant %s", html, want)
	}

	same := appendNoteHTML(html, "<p>dos</p>\n", item, cit.ParentURI)
	if strings.Count(same, "data-citation-items") != 1 || !strings.Contains(same, "<p>uno</p>\n<p>dos</p>\n</div>") {
		t.Fatalf("append same item: %s", same)
	}
	if got := citationItems(t, same); len(got) != 1 {
		t.Fatalf("citation items duplicated: %d", len(got))
	}

	other := noteCitation{ParentURI: "http://zotero.org/users/1/items/OTHER001", ItemData: map[string]any{"type": "book"}}
	merged := appendNoteHTML(same, "<p>tres</p>", citationItemJSON(other), other.ParentURI)
	if got := citationItems(t, merged); len(got) != 2 {
		t.Fatalf("citation items after merge: %d", len(got))
	}

	imported := `<div class="zotero-note znv1"><div data-schema-version="8"><p>vieja</p><div><p>dentro</p></div></div></div>`
	out := appendNoteHTML(imported, "<p>nueva</p>", item, cit.ParentURI)
	if !strings.HasPrefix(out, `<div class="zotero-note znv1"><div data-citation-items="`) ||
		!strings.HasSuffix(out, `<div><p>dentro</p></div><p>nueva</p></div></div>`) {
		t.Fatalf("append to imported note: %s", out)
	}

	plain := appendNoteHTML("<p>sin envoltura</p>", "<p>x</p>", "", "")
	if plain != `<div data-schema-version="9"><p>sin envoltura</p><p>x</p></div>` {
		t.Fatalf("wrap plain note: %s", plain)
	}
}

var citationItemsAttr = regexp.MustCompile(`data-citation-items="([^"]*)"`)

func citationItems(t *testing.T, html string) []json.RawMessage {
	t.Helper()
	m := citationItemsAttr.FindStringSubmatch(html)
	if m == nil {
		t.Fatalf("no data-citation-items in %s", html)
	}
	raw, ok := uriDecode(m[1])
	if !ok {
		t.Fatalf("bad encoding %s", m[1])
	}
	var list []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		t.Fatal(err)
	}
	return list
}

func seedNoteAnnots(t *testing.T, r *nativeReader, st annotStore) {
	t.Helper()
	wp3bSeedAnnot(t, r, st, "HLT00001", "la luz de la tarde", "primera", "")
	wp3bSeedAnnot(t, r, st, "HLT00002", "la sombra", "", "")
	r.loadAnnotations()
}

func TestAddToNoteSavesZoteroNote(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gotero.db")
	st := fixtureStore(t, path, 1)
	annots := reader.NewMemoryAnnotations()
	r := demoReaderFor(t, st, "ATT00001", 4, annots)
	seedNoteAnnots(t, r, annots)
	if !r.addToNote("HLT00001") {
		t.Fatalf("addToNote failed: %s", r.status)
	}
	np := r.notesPtr()
	first := np.current
	if !r.addToNote("HLT00002") {
		t.Fatalf("second addToNote failed: %s", r.status)
	}
	if np.current != first || len(np.notes) != 1 {
		t.Fatalf("second annotation went to a new note: %d notes", len(np.notes))
	}
	r.close()
	st.Close()

	st = fixtureStore(t, path, 0)
	defer st.Close()
	kids, err := st.Children(context.Background(), 1, "ITEM0001")
	if err != nil {
		t.Fatal(err)
	}
	var notes []connector.Item
	for _, k := range kids {
		if k.Data.ItemType == "note" {
			notes = append(notes, k)
		}
	}
	if len(notes) != 1 || notes[0].Key != first {
		t.Fatalf("notes after reload: %+v", notes)
	}
	html := notes[0].Data.Note
	if !strings.HasPrefix(html, `<div data-citation-items="`) || !strings.HasSuffix(html, `</div>`) || !strings.Contains(html, `data-schema-version="9"`) {
		t.Fatalf("note wrapper: %s", html)
	}
	if got := citationItems(t, html); len(got) != 1 || !strings.Contains(string(got[0]), `"uris":["`+fixtureUserURI+`/items/ITEM0001"]`) {
		t.Fatalf("citation items: %s", got)
	}
	paras := regexp.MustCompile(`<p><span class="highlight" data-annotation="([^"]+)">“([^”]*)”</span> <span class="citation" data-citation="[^"]+">\(<span class="citation-item">([^<]+)</span>\)</span>([^<]*)</p>`).FindAllStringSubmatch(html, -1)
	if len(paras) != 2 {
		t.Fatalf("paragraphs: %s", html)
	}
	if paras[0][2] != "la luz de la tarde" || paras[0][3] != "Ondarre, 2016, p. 1" || paras[0][4] != " primera" || paras[1][2] != "la sombra" || paras[1][4] != "" {
		t.Fatalf("paragraph content: %q", paras)
	}
	raw, _ := uriDecode(paras[0][1])
	var ann storedAnnotation
	if err := json.Unmarshal([]byte(raw), &ann); err != nil {
		t.Fatal(err)
	}
	if ann.AttachmentURI != fixtureUserURI+"/items/ATT00001" || ann.AnnotationKey != "HLT00001" || ann.Color != "#ffd400" || ann.PageLabel != "1" || ann.CitationItem == nil {
		t.Fatalf("data-annotation: %s", raw)
	}
	unsynced, err := st.UnsyncedKeys(context.Background(), sync.Library{Type: sync.UserLibrary, ID: 1}, sync.TypeItem)
	if err != nil {
		t.Fatal(err)
	}
	if len(unsynced) != 1 || unsynced[0] != first {
		t.Fatalf("unsynced items = %v, want the note", unsynced)
	}
}

func TestNotesPaneCreateDragAndButton(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gotero.db")
	st := fixtureStore(t, path, 1)
	defer st.Close()
	annots := reader.NewMemoryAnnotations()
	r := demoReaderFor(t, st, "ATT00001", 4, annots)
	r.opts.NoteDB = st
	r.opts.NoteHub = &noteHub{}
	defer r.close()
	seedNoteAnnots(t, r, annots)
	if !wp3aActive() {
		r.toggleNotes()
	}
	tt := newV1Tester(t, wp3bNotesViewHarness(r), 1400, 900)
	wp3bSettle(tt, 6)
	if wp3aActive() {
		if err := tt.Click("开/合内容窗格"); err != nil {
			t.Fatal(err)
		}
		wp3bSettle(tt, 2)
		if err := tt.Click("笔记"); err != nil {
			t.Fatal(err)
		}
		wp3bSettle(tt, 2)
	}
	for _, want := range []string{"条目笔记", "拖一条批注到这里，或点 + 新建笔记"} {
		if !tt.HasText(want) {
			t.Fatalf("pane missing %q: %v", want, tt.Texts())
		}
	}
	addItemNote(t, tt)
	wp3bSettle(tt, 2)
	np := r.notesPtr()
	if len(np.notes) != 1 || np.current == "" {
		t.Fatalf("new note: %d notes", len(np.notes))
	}
	if _, ok := tt.Find("返回笔记列表"); !ok {
		t.Fatal("new note not opened")
	}
	if err := tt.Click("返回笔记列表"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if np.current != "" || !tt.HasText("未命名笔记") {
		t.Fatalf("back to list: %v", tt.Texts())
	}

	r.sideTab = 2
	r.wp3bBump()
	wp3bSettle(tt, 3)
	card, ok := tt.Find("la sombra")
	if !ok {
		t.Fatalf("no annotation card: %v", tt.Texts())
	}
	pane, ok := tt.Find("右侧窗格")
	if !ok {
		t.Fatal("no notes pane")
	}
	x0, y0 := card.X+card.W/2, card.Y+card.H/2
	x1, y1 := pane.X+pane.W/2, pane.Y+pane.H-80
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	for i := 1; i <= 10; i++ {
		f := float32(i) / 10
		tt.MoveTo(ui.Point{X: x0 + (x1-x0)*f, Y: y0 + (y1-y0)*f})
	}
	tt.Release(ui.Point{X: x1, Y: y1})
	wp3bSettle(tt, 3)
	if len(np.notes) != 2 {
		t.Fatalf("drop did not create a note: %d notes, status %q", len(np.notes), r.status)
	}
	dropped, _ := r.noteByKey(np.current)
	if !strings.Contains(dropped.Data.Note, "la sombra") || !strings.Contains(dropped.Data.Note, `class="highlight"`) {
		t.Fatalf("dropped note: %s", dropped.Data.Note)
	}

	if err := tt.Click("la luz de la tarde"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if err := tt.Click("加到笔记"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if len(hubScopeOptions) == 0 {
		r.saveReaderNote()
		r.loadNotes()
	}
	after, _ := r.noteByKey(dropped.Key)
	if len(np.notes) != 2 || !strings.Contains(after.Data.Note, "la luz de la tarde") {
		t.Fatalf("button did not append to the open note: %s", after.Data.Note)
	}
	if !tt.HasText("la luz de la tarde") {
		t.Fatalf("editor does not show the note: %v", tt.Texts())
	}
	kids, _ := st.Children(context.Background(), 1, "ITEM0001")
	if len(kids) != 3 {
		t.Fatalf("children after reload = %d", len(kids))
	}
}

func TestAnnotationParagraphMatchesZoteroNotes(t *testing.T) {
	a := testApp(t)
	rows, err := a.st.Query(`SELECT html FROM notes WHERE html LIKE '%<span class="highlight" data-annotation=%' LIMIT 20`)
	if err != nil {
		t.Fatal(err)
	}
	var htmls []string
	for rows.Next() {
		htmls = append(htmls, rows.Str("html"))
	}
	if len(htmls) == 0 {
		t.Skip("no Zotero annotation notes in the library")
	}
	para := regexp.MustCompile(`<p><span class="(highlight|underline)" data-annotation="([^"]+)">“((?:[^”<]|<br>)*)”</span> <span class="citation" data-citation="([^"]+)">\(<span class="citation-item">[^<]*</span>\)</span>([^<]*)</p>`)
	unescape := strings.NewReplacer("<br>", "\n", "&nbsp;", " ", "&lt;", "<", "&gt;", ">", "&amp;", "&")
	libs, _ := a.st.Libraries(context.Background())
	checked := 0
	for _, html := range htmls {
		for _, m := range para.FindAllStringSubmatch(html, -1) {
			raw, ok := uriDecode(m[2])
			if !ok {
				t.Fatalf("bad data-annotation %s", m[2])
			}
			var stored storedAnnotation
			if err := json.Unmarshal([]byte(raw), &stored); err != nil || stored.CitationItem == nil || len(stored.CitationItem.URIs) != 1 {
				continue
			}
			parentURI := stored.CitationItem.URIs[0]
			parentKey := parentURI[strings.LastIndex(parentURI, "/")+1:]
			attKey := stored.AttachmentURI[strings.LastIndex(stored.AttachmentURI, "/")+1:]
			base := strings.TrimSuffix(stored.AttachmentURI, "/items/"+attKey)
			if _, err := a.st.Item(context.Background(), libs[0].ID, parentKey); err != nil {
				continue
			}
			r := &nativeReader{}
			r.opts = nativeOptions{Key: attKey, Notes: a.st, LibraryID: libs[0].ID, LibraryURI: base}
			r.notesPtr().parent = parentKey
			cit, err := r.noteCitation()
			if err != nil {
				t.Fatal(err)
			}
			got := annotationParagraph(noteAnnotation{
				Key:       stored.AnnotationKey,
				Type:      m[1],
				Text:      unescape.Replace(m[3]),
				Comment:   unescape.Replace(strings.TrimSpace(m[5])),
				Color:     stored.Color,
				PageLabel: stored.PageLabel,
				Position:  string(stored.Position),
			}, cit)
			if got != m[0] {
				t.Fatalf("regenerated paragraph differs\n got %s\nwant %s", got, m[0])
			}
			checked++
		}
	}
	if checked == 0 {
		t.Skip("no comparable paragraphs")
	}
	t.Logf("matched %d Zotero paragraphs byte for byte", checked)
}
