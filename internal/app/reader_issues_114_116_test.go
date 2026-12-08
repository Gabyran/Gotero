package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/reader"
)

func issueReaderWithPrefs(t *testing.T, prefs map[string]string) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester) {
	t.Helper()
	doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "en.pdf"))
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{
		Key:         "ISS114",
		Title:       "en.pdf",
		Author:      "Gabi",
		Store:       st,
		ViewState:   st,
		LibraryID:   1,
		LibraryType: "user",
		Pref: func(key, def string) string {
			if prefs != nil {
				if v, ok := prefs[key]; ok {
					return v
				}
			}
			return def
		},
	})
	r.dispose = done
	t.Cleanup(r.close)
	tt := newV1Tester(t, r.view, 1280, 900)
	settle(tt, 10)
	r.relayout(r.mainPane().viewW)
	settle(tt, 2)
	return r, st, tt
}

func dragChars(t *testing.T, r *nativeReader, tt *ui.Tester, fromIdx, toIdx int) {
	t.Helper()
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(pt.Chars) <= toIdx {
		t.Fatalf("page text: %v len=%d", err, len(pt.Chars))
	}
	ox, oy := textPageOrigin(r)
	z := r.layout.Zoom
	r0 := pt.Chars[fromIdx].Rect
	r1 := pt.Chars[toIdx].Rect
	x0, y0 := ox+(r0.X0+r0.X1)/2*z, oy+(r0.Y0+r0.Y1)/2*z
	x1, y1 := ox+(r1.X0+r1.X1)/2*z, oy+(r1.Y0+r1.Y1)/2*z
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x1, Y: y1})
	tt.Release(ui.Point{X: x1, Y: y1})
	settle(tt, 3)
}

func TestIssue114HighlightAndUnderlineContinuousMode(t *testing.T) {
	r, _, tt := issueReaderWithPrefs(t, nil)

	// Activate Highlight tool and create two consecutive highlights without re-clicking toolbar.
	if err := tt.Click("高亮"); err != nil {
		t.Fatalf("click highlight tool: %v", err)
	}
	settle(tt, 2)
	if r.tool != toolHighlight {
		t.Fatalf("tool after clicking highlight = %d, want %d", r.tool, toolHighlight)
	}
	dragChars(t, r, tt, 0, 8)
	if r.tool != toolHighlight {
		t.Fatalf("highlight tool auto-disabled after first highlight: got tool=%d", r.tool)
	}
	dragChars(t, r, tt, 12, 22)
	if r.tool != toolHighlight {
		t.Fatalf("highlight tool auto-disabled after second highlight: got tool=%d", r.tool)
	}
	if len(r.annots) != 2 || r.annots[0].Type != nreader.TypeHighlight || r.annots[1].Type != nreader.TypeHighlight {
		t.Fatalf("expected 2 highlights, got %+v", r.annots)
	}

	// Esc exits continuous highlight mode back to select.
	tt.Key(0, ui.KeyEscape)
	settle(tt, 2)
	if r.tool != toolSelect {
		t.Fatalf("Esc did not exit highlight mode: tool=%d", r.tool)
	}

	// Activate Underline tool and create two consecutive underlines without re-clicking toolbar.
	if err := tt.Click("下划线"); err != nil {
		t.Fatalf("click underline tool: %v", err)
	}
	settle(tt, 2)
	if r.tool != toolUnderline {
		t.Fatalf("tool after clicking underline = %d, want %d", r.tool, toolUnderline)
	}
	dragChars(t, r, tt, 25, 34)
	if r.tool != toolUnderline {
		t.Fatalf("underline tool auto-disabled after first underline: got tool=%d", r.tool)
	}
	dragChars(t, r, tt, 36, 45)
	if r.tool != toolUnderline {
		t.Fatalf("underline tool auto-disabled after second underline: got tool=%d", r.tool)
	}
	underlines := 0
	for _, a := range r.annots {
		if a.Type == nreader.TypeUnderline {
			underlines++
		}
	}
	if underlines != 2 {
		t.Fatalf("expected 2 underlines, got %d", underlines)
	}

	// Clicking the active Underline button again exits back to select.
	if err := tt.Click("下划线"); err != nil {
		t.Fatalf("click underline tool again: %v", err)
	}
	settle(tt, 2)
	if r.tool != toolSelect {
		t.Fatalf("re-clicking underline tool did not exit to select: tool=%d", r.tool)
	}
}

func TestIssue114TextBoxToolRespectsAutoDisablePref(t *testing.T) {
	r, _, tt := issueReaderWithPrefs(t, map[string]string{prefAutoDisableTextTool: "false"})
	if err := tt.Click("新增文字"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	ox := pane.canvasX + box.X - pane.scrollX
	oy := pane.canvasY + box.Y - pane.scroll
	pt := ui.Point{X: ox + 120*pane.layout.Zoom, Y: oy + 300*pane.layout.Zoom}
	tt.Press(pt, 0)
	tt.Release(pt)
	settle(tt, 3)
	if r.tool != toolText {
		t.Fatalf("toolText should stay active when prefAutoDisableTextTool=false, got tool=%d", r.tool)
	}
}
