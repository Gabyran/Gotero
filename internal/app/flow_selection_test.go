//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func selectAllOfRow(tt *ui.Tester, r *flowReader, row int) {
	rect := r.rowRects[row]
	tt.Press(rect.X+1, rect.Y+2)
	tt.Move(rect.X+rect.W-2, rect.Y+rect.H-2)
	tt.Release(rect.X+rect.W-2, rect.Y+rect.H-2)
	tt.Move(rect.X+rect.W-1, rect.Y+rect.H-1)
}

func selectedDocText(t *testing.T, r *flowReader) string {
	t.Helper()
	ch := r.currentChapter()
	if ch == nil || ch.doc == nil {
		return ""
	}
	text := ch.doc.Text()
	parts := r.selectionParts()
	if len(parts) == 0 {
		return ""
	}
	var out []string
	for _, p := range parts {
		out = append(out, utf16Slice(text, p.DocStart, p.DocEnd))
	}
	return strings.Join(out, "\n")
}

func TestFlowSelectionSingleLine(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: "<p>Una línea breve de texto.</p><p>Otra línea.</p>"}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 10)
	selectAllOfRow(tt, r, 2)
	flowSettle(tt, 3)
	if got, want := selectedDocText(t, r), "Una línea breve de texto."; got != want {
		t.Fatalf("selection = %q, want %q", got, want)
	}
}

func TestFlowSelectionAcrossLines(t *testing.T) {
	long := strings.Repeat("palabra ", 40) + "final."
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: "<p>" + long + "</p>"}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 10)
	rect := r.rowRects[2]
	if rect.H < 60 {
		t.Fatalf("paragraph is not multiline: %+v", rect)
	}
	selectAllOfRow(tt, r, 2)
	flowSettle(tt, 3)
	if got, want := selectedDocText(t, r), strings.Repeat("palabra ", 40)+"final."; got != want {
		t.Fatalf("selection = %q, want %q", got, want)
	}
}

func TestFlowSelectionAcrossParagraphsBackwards(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: "<p>Primero uno dos.</p><p>Segundo tres cuatro.</p>"}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 10)
	row1, row2 := r.rowRects[2], r.rowRects[3]
	tt.Press(row2.X+row2.W-2, row2.Y+row2.H-2)
	tt.Move(row1.X+1, row1.Y+2)
	tt.Release(row1.X+1, row1.Y+2)
	tt.Move(row1.X+2, row1.Y+3)
	flowSettle(tt, 3)
	if got, want := selectedDocText(t, r), "Primero uno dos.\nSegundo tres cuatro."; got != want {
		t.Fatalf("backwards selection = %q, want %q", got, want)
	}
	if !strings.Contains(r.selectionPlainText(), "\n") {
		t.Fatalf("copy text lost the newline: %q", r.selectionPlainText())
	}
}

func TestFlowSelectionChinese(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: "<p>中文段落里选字要准确。</p><p>第二段文字。</p>"}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 10)
	row1, row2 := r.rowRects[2], r.rowRects[3]
	tt.Press(row1.X+1, row1.Y+2)
	tt.Move(row2.X+40, row2.Y+row2.H-2)
	tt.Release(row2.X+40, row2.Y+row2.H-2)
	tt.Move(row2.X+41, row2.Y+row2.H-1)
	flowSettle(tt, 3)
	got := selectedDocText(t, r)
	if !strings.HasPrefix(got, "中文段落里选字要准确。\n第二段") {
		t.Fatalf("chinese selection = %q", got)
	}
}

func TestFlowSelectionWithBoldAndLink(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: `<p>Antes <b>negrita</b> en medio <a href="https://example.org">enlace</a> al final.</p>`}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 10)
	selectAllOfRow(tt, r, 2)
	flowSettle(tt, 3)
	if got, want := selectedDocText(t, r), "Antes negrita en medio enlace al final."; got != want {
		t.Fatalf("selection = %q, want %q", got, want)
	}
}

func TestFlowSelectionDoubleClickWord(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: "<p>primera palabra</p><p>enérgica</p>"}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 10)
	row := r.rowRects[3]
	x := row.X + 20
	y := row.Y + 10
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	flowSettle(tt, 3)
	if got := selectedDocText(t, r); got != "enérgica" {
		t.Fatalf("double click selected %q, want enérgica", got)
	}
}

func TestFlowSelectionDoubleClickChinese(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: "<p>中文段落里选字要准确。</p>"}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 10)
	row := r.rowRects[2]
	text := "中文段落里选字要准确。"
	x := row.X + row.W*float32(4)/float32(len(text)+2)
	y := row.Y + 10
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	flowSettle(tt, 3)
	got := selectedDocText(t, r)
	if got == "" || len([]rune(got)) > 4 {
		t.Fatalf("double click on chinese selected %q", got)
	}
}

func TestFlowSelectionKeepsOffscreenBlocks(t *testing.T) {
	var body strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&body, "<p>Párrafo %d con palabras suficientes para llenar una línea entera de texto.</p>", i)
	}
	r := flowReaderOpts(t, buildFlowEPUB(t, []flowTestChapter{{title: "Largo", body: body.String()}}), "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 10)
	selectAllOfRow(tt, r, 2)
	flowSettle(tt, 2)
	parts := r.selectionParts()
	if len(parts) != 1 {
		t.Fatalf("parts = %+v", parts)
	}
	want := selectedDocText(t, r)
	r.scroll.Y += 3000
	flowSettle(tt, 6)
	if got := len(r.selectionParts()); got != 1 {
		t.Fatalf("selection lost offscreen blocks: %d parts", got)
	}
	if got := selectedDocText(t, r); got != want {
		t.Fatalf("selection changed to %q, want %q", got, want)
	}
	if r.builtBlocks >= 60 {
		t.Fatalf("built %d blocks", r.builtBlocks)
	}
}
