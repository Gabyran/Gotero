package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"gotero/internal/sync"
)

func addSyncedNote(t *testing.T, a *App, key, parent, html string) int64 {
	t.Helper()
	data := map[string]any{
		"itemType": "note", "note": html, "parentItem": parent,
		"dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00",
	}
	if err := a.st.PutObject(context.Background(), noteLib, sync.TypeItem, &sync.Object{Key: key, Version: 4, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
	a.loadChildren()
	a.reload()
	return itemIDByKey(t, a, key)
}

func TestSelectedNoteShowsInItemPane(t *testing.T) {
	a, _ := noteTestApp(t)
	id := addSyncedNote(t, a, "NOTE0003", "", `<div data-schema-version="9"><p>独立草稿</p></div>`)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	frames(tt, 2)
	if err := tt.Click("独立草稿"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if a.ned == nil || a.ned.id != id || a.ned.note.ReadOnly || a.ned.viewOnly {
		t.Fatalf("editor %+v, want editable note %d", a.ned, id)
	}
	for _, want := range []string{"独立草稿", "加粗", "已保存", "独立笔记"} {
		if !tt.HasText(want) {
			t.Errorf("note pane lacks %q: %v", want, tt.Texts())
		}
	}
	a.ned.focusEditor()
	frames(tt, 2)
	editorDocEnd(t, tt)
	tt.Type("改")
	tt.Frame()
	if got := storedNote(t, a, id); !strings.Contains(got, "独立草稿") || strings.Contains(got, "改") {
		t.Fatalf("saved before the pause: %q", got)
	}
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if got := storedNote(t, a, id); !strings.Contains(got, "独立草稿改") {
		t.Fatalf("saved %q", got)
	}
	if keys := unsynced(t, a); len(keys) != 1 || keys[0] != "NOTE0003" {
		t.Errorf("pending sync %v", keys)
	}
}

func TestSwitchingBetweenChildNotesKeepsInput(t *testing.T) {
	a, _ := noteTestApp(t)
	first := itemIDByKey(t, a, "NOTE0001")
	second := addSyncedNote(t, a, "NOTE0003", "BOOK0001", `<div data-schema-version="9"><p>第二条笔记</p></div>`)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	a.expandItem(itemIDByKey(t, a, "BOOK0001"))
	frames(tt, 2)
	if err := tt.Click("第一条笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	a.ned.focusEditor()
	frames(tt, 2)
	editorDocEnd(t, tt)
	tt.Type("甲")
	tt.Frame()
	if err := tt.Click("第二条笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if got := storedNote(t, a, first); !strings.Contains(got, "空间甲") {
		t.Fatalf("first note lost its input: %q", got)
	}
	if a.ned == nil || a.ned.id != second || a.ned.dirty {
		t.Fatalf("second note editor %+v", a.ned)
	}
	if !tt.HasText("第二条笔记") || !tt.HasText("加粗") {
		t.Errorf("second note not editable in the pane: %v", tt.Texts())
	}
	a.ned.focusEditor()
	frames(tt, 2)
	editorDocEnd(t, tt)
	tt.Type("乙")
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if got := storedNote(t, a, second); !strings.Contains(got, "第二条笔记乙") {
		t.Fatalf("second note saved %q", got)
	}
	if err := tt.Click("第一条笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if a.ned == nil || a.ned.id != first || !strings.Contains(a.ned.doc.Text().String(), "甲") {
		t.Fatalf("back to the first note: %+v", a.ned)
	}
	if keys := unsynced(t, a); len(keys) != 2 {
		t.Errorf("pending sync %v", keys)
	}
}

func TestNoteInTrashIsReadOnly(t *testing.T) {
	a, _ := noteTestApp(t)
	id := addSyncedNote(t, a, "NOTE0003", "", `<div data-schema-version="9"><p>回收站笔记</p></div>`)
	note, err := a.st.Note(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.TrashItems([]int64{id}); err != nil {
		t.Fatal(err)
	}
	a.goNav("trash")
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	frames(tt, 2)
	if err := tt.Click("回收站笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if a.ned == nil || a.ned.id != id || !a.ned.viewOnly {
		t.Fatalf("editor %+v, want a read-only view of note %d", a.ned, id)
	}
	if tt.HasText("加粗") || tt.HasText("暂不能编辑") || !tt.HasText("只读") || !tt.HasText("回收站笔记") {
		t.Errorf("trash note pane texts %v", tt.Texts())
	}
	a.ned.focusEditor()
	frames(tt, 2)
	tt.Type("改动")
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if got := storedNote(t, a, id); got != note.HTML {
		t.Fatalf("read-only note rewritten: %q", got)
	}
	if a.ned.dirty {
		t.Error("read-only note marked as edited")
	}
}
