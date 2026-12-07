//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func TestNoteEditorPicksUpAnotherEditorsSave(t *testing.T) {
	a, _ := noteTestApp(t)
	child := itemIDByKey(t, a, "NOTE0001")
	hub := a.noteHub()
	first := loadNoteEditor(a.st, hub, child)
	second := loadNoteEditor(a.st, hub, child)
	tt := ui.NewTester(func(c *ui.Context) {
		second.tick(c, a.st, hub, func() {
			if err := second.save(a.st, hub); err != nil {
				t.Error(err)
			}
		})
		ui.Text(c, second.doc.Text().String())
	}, 600, 400)
	tt.Frame()

	first.doc.SetText(richtext.ParseHTML("<p>甲改的</p>"))
	if err := first.save(a.st, hub); err != nil {
		t.Fatal(err)
	}
	saved := storedNote(t, a, child)
	if got := second.doc.Text().String(); got != "第一条笔记\n时间与空间" {
		t.Fatalf("second editor changed before its tick: %q", got)
	}
	tt.Frame()
	if got := second.doc.Text().String(); got != "甲改的" {
		t.Fatalf("second editor kept %q, want the other editor's text", got)
	}
	if second.saved != saved || second.rev != hub.rev {
		t.Errorf("second editor saved %q rev %d, want %q rev %d", second.saved, second.rev, saved, hub.rev)
	}
	if !tt.HasText("甲改的") {
		t.Errorf("pane shows %v", tt.Texts())
	}

	second.doc.SetText(richtext.ParseHTML("<p>乙改的</p>"))
	tt.Frame()
	if !second.dirty {
		t.Fatal("typing did not mark the second editor dirty")
	}
	first.doc.SetText(richtext.ParseHTML("<p>甲又改的</p>"))
	if err := first.save(a.st, hub); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := second.doc.Text().String(); got != "乙改的" {
		t.Fatalf("unsaved edits overwritten with %q", got)
	}
	if !second.dirty {
		t.Error("second editor lost its pending edits")
	}
}
