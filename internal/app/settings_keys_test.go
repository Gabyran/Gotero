package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestKeyPrefTakesEffectInLibrary(t *testing.T) {
	a, _ := searchApp(t)
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	tt.Frame()
	if !tt.Focused("快速搜索") {
		t.Fatal("默认的 ⌘⇧K 没有聚焦快速搜索框")
	}
	a.srch.focus = false
	if err := a.st.SetPref("keys.quicksearch", "G"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	tt.Frame()
	if !tt.Focused("快速搜索") {
		t.Fatal("改成 G 后 ⌘⇧G 没有聚焦快速搜索框")
	}
	a.srch.focus = false
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	tt.Frame()
	if a.srch.focus {
		t.Fatal("旧的 ⌘⇧K 仍然生效")
	}
}

func TestKeyConflictDoesNotFireShadowedCommand(t *testing.T) {
	a, _ := searchApp(t)
	if err := a.st.SetPref("keys.newNote", "K"); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	before := len(a.items)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	tt.Frame()
	if !tt.Focused("快速搜索") {
		t.Fatal("冲突的 ⌘⇧K 没有触发快速搜索")
	}
	if len(a.items) != before {
		t.Fatalf("冲突的 ⌘⇧K 同时新建了条目：%d -> %d", before, len(a.items))
	}
}
