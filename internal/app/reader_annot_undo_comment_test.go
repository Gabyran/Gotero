package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestUndoneCommentStaysUndoneAfterLeaving(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	closeSidebar(r, tt)
	const key = "CSEL0001"
	clickCanvasAnnot(r, tt, key)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	tt.Type("draft")
	pauseTyping(tt)
	tt.Key(0, ui.KeyEscape)
	settle(tt, 3)
	if got := storedComment(t, st, key); got != "draft" {
		t.Fatalf("stored comment = %q, want %q", got, "draft")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt, 3)
	if got := storedComment(t, st, key); got != "" {
		t.Fatalf("undo left the comment %q", got)
	}
	if r.active != key {
		t.Fatalf("undo dropped the selection: active=%q", r.active)
	}
	if got := mirrorOf(r, &r.commentDraft).Peek(); got != "" {
		t.Fatalf("the comment area still holds the undone comment: %q", got)
	}
	tt.ClickAt(ui.Point{X: r.canvasX + r.viewW/2, Y: r.canvasY + r.viewH - 60})
	settle(tt, 4)
	if r.active != "" {
		t.Fatalf("clicking the blank page kept the selection: active=%q", r.active)
	}
	if got := storedComment(t, st, key); got != "" {
		t.Fatalf("leaving the annotation wrote the undone comment back: %q", got)
	}

	clickCanvasAnnot(r, tt, key)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	settle(tt, 3)
	if got := storedComment(t, st, key); got != "draft" {
		t.Fatalf("redo gave %q, want %q", got, "draft")
	}
	tt.ClickAt(ui.Point{X: r.canvasX + r.viewW/2, Y: r.canvasY + r.viewH - 60})
	settle(tt, 4)
	if got := storedComment(t, st, key); got != "draft" {
		t.Fatalf("leaving after redo lost the comment: %q", got)
	}
}
