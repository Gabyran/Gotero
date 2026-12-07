//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func noteFontItem(t *testing.T, a *App, label string) bool {
	t.Helper()
	return viewMenuItem(t, a, "笔记字体大小", label).Checked
}

func TestNoteEditorUsesFontSizePref(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := ui.NewTester(a.view, 1600, 900)
	book := itemIDByKey(t, a, "BOOK0001")
	a.rows.Open.Add(book)
	frames(tt, 2)
	if err := tt.Click("第一条笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 4)
	if a.ned == nil {
		t.Fatal("no note editor")
	}
	if got := a.ned.textSize(); got != float32(noteFontSizeDefault) {
		t.Fatalf("editor size %v, want %v", got, noteFontSizeDefault)
	}
	small := inkPixels(tt.Image())

	chooseViewItem(t, a, tt, "笔记字体大小", "24")
	if got := a.ned.textSize(); got != 24 {
		t.Fatalf("editor size after choosing 24 = %v", got)
	}
	big := inkPixels(tt.Image())
	if big < small*3/2 {
		t.Fatalf("note text ink %d at 24, %d at 14: the editor kept its size", big, small)
	}

	chooseViewItem(t, a, tt, "笔记字体大小", "11")
	smaller := inkPixels(tt.Image())
	if smaller >= small {
		t.Fatalf("note text ink %d at 11, %d at 14: the editor kept its size", smaller, small)
	}
}
