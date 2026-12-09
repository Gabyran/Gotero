package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/store"
)

func hasAppTag(a *App, id int64, name string) bool {
	for _, tg := range a.srch.itemTags[id] {
		if tg.Name == name {
			return true
		}
	}
	return false
}

func hasStoredTag(t *testing.T, st *store.Store, id int64, name string) bool {
	t.Helper()
	d, err := st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	return slices.Contains(d.Tags, name)
}

func TestDigitColorTagShortcutsSingleAndMultiSelect(t *testing.T) {
	prevLang := i18n.Current()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() { i18n.SetLocale(prevLang) })

	f := newLibFixture(t)
	if err := f.a.st.SetTagColors([]store.TagColor{
		{Name: "/done", Color: "#6d9b7e"},
		{Name: "/reading", Color: "#c8963a"},
	}); err != nil {
		t.Fatal(err)
	}
	f.a.tagselAfterWrite()
	f.tt.Frame()

	idA := f.item["ITEMAAAA"]
	idB := f.item["ITEMBBBB"]

	f.click("Arco de la niebla")
	f.tt.Frame()
	f.tt.Key(0, ui.Key1)
	f.tt.Frame()
	if !hasAppTag(f.a, idA, "/done") || !hasStoredTag(t, f.a.st, idA, "/done") {
		t.Fatalf("key 1 did not add /done: itemTags=%v", f.a.srch.itemTags[idA])
	}
	if status := f.a.sig().status.Peek(); !strings.Contains(status, "/done") {
		t.Fatalf("unexpected zh status after add: %q", status)
	}

	f.tt.Key(0, ui.Key1)
	f.tt.Frame()
	if hasAppTag(f.a, idA, "/done") || hasStoredTag(t, f.a.st, idA, "/done") {
		t.Fatalf("key 1 again did not remove /done: itemTags=%v", f.a.srch.itemTags[idA])
	}

	f.a.tagselSetColor("/important", "#5fb236", 2)
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.tt.Frame()
	f.tt.Key(0, ui.Key3)
	f.tt.Frame()
	if !hasAppTag(f.a, idA, "/important") || !hasStoredTag(t, f.a.st, idA, "/important") {
		t.Fatalf("key 3 did not add newly assigned color tag /important: itemTags=%v", f.a.srch.itemTags[idA])
	}

	if _, err := f.a.st.ToggleTag([]int64{idA}, "/reading"); err != nil {
		t.Fatal(err)
	}
	f.a.tagselAfterWrite()
	f.tt.Frame()

	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Bajo la niebla")
	f.tt.Frame()
	f.tt.Key(0, ui.Key2)
	f.tt.Frame()
	if !hasAppTag(f.a, idA, "/reading") || !hasAppTag(f.a, idB, "/reading") {
		t.Fatalf("key 2 on mixed selection should add to missing item: A=%v B=%v", f.a.srch.itemTags[idA], f.a.srch.itemTags[idB])
	}
	if !hasStoredTag(t, f.a.st, idB, "/reading") {
		t.Fatalf("stored tag missing on ITEMBBBB")
	}

	f.tt.Key(0, ui.Key2)
	f.tt.Frame()
	if hasAppTag(f.a, idA, "/reading") || hasAppTag(f.a, idB, "/reading") {
		t.Fatalf("key 2 when all selected have tag should remove from all: A=%v B=%v", f.a.srch.itemTags[idA], f.a.srch.itemTags[idB])
	}
	if hasStoredTag(t, f.a.st, idA, "/reading") || hasStoredTag(t, f.a.st, idB, "/reading") {
		t.Fatalf("stored tag still present after remove-all")
	}

	i18n.SetLocale(i18n.EnUS)
	f.click("Arco de la niebla")
	f.tt.Frame()
	f.tt.Key(0, ui.Key1)
	f.tt.Frame()
	statusEnAdd := f.a.sig().status.Peek()
	if !strings.Contains(statusEnAdd, "/done") || strings.Contains(statusEnAdd, "已") || !strings.Contains(strings.ToLower(statusEnAdd), "added") {
		t.Fatalf("expected English status on add in EnUS, got %q", statusEnAdd)
	}
	f.tt.Key(0, ui.Key1)
	f.tt.Frame()
	statusEnRm := f.a.sig().status.Peek()
	if !strings.Contains(statusEnRm, "/done") || strings.Contains(statusEnRm, "已") || !strings.Contains(strings.ToLower(statusEnRm), "removed") {
		t.Fatalf("expected English status on remove in EnUS, got %q", statusEnRm)
	}
}

func TestDigitColorTagShortcutsIgnoreInputsAndUnfocusedList(t *testing.T) {
	f := newLibFixture(t)
	if err := f.a.st.SetTagColors([]store.TagColor{
		{Name: "/done", Color: "#6d9b7e"},
	}); err != nil {
		t.Fatal(err)
	}
	f.a.tagselAfterWrite()
	f.tt.Frame()

	idA := f.item["ITEMAAAA"]
	f.click("Arco de la niebla")
	f.tt.Frame()

	f.a.focusSearch()
	f.tt.Frame()
	f.tt.Key(0, ui.Key1)
	f.tt.Type("1")
	f.tt.Frame()
	if hasAppTag(f.a, idA, "/done") {
		t.Fatalf("digit key inside quick search should not toggle color tag")
	}
	if f.a.srch.text != "1" {
		t.Fatalf("quick search text = %q, want %q", f.a.srch.text, "1")
	}
	f.a.setQuickText("")
	f.a.runFilter()
	f.tt.Frame()

	f.a.focusNav()
	f.tt.Frame()
	f.tt.Key(0, ui.Key1)
	f.tt.Frame()
	if hasAppTag(f.a, idA, "/done") {
		t.Fatalf("digit key while sidebar focused should not toggle color tag")
	}

	f.click("Arco de la niebla")
	f.tt.Frame()
	f.a.startRemark(idA)
	f.tt.Frame()
	f.tt.Key(0, ui.Key1)
	f.tt.Frame()
	f.a.ess.remID = 0
	f.a.refreshRows()
	f.tt.Frame()
	if hasAppTag(f.a, idA, "/done") {
		t.Fatalf("digit key during inline remark edit should not toggle color tag")
	}

	f.a.ed.sig().key.Set("head")
	f.tt.Frame()
	f.tt.Key(0, ui.Key1)
	f.tt.Frame()
	f.a.ed.sig().key.Set("")
	f.tt.Frame()
	if hasAppTag(f.a, idA, "/done") {
		t.Fatalf("digit key during detail inline edit should not toggle color tag")
	}

	f.a.quickTagOpen()
	f.tt.Frame()
	f.tt.Key(0, ui.Key1)
	f.tt.Frame()
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if hasAppTag(f.a, idA, "/done") {
		t.Fatalf("digit key while quick-tag modal open should not toggle color tag")
	}

	f.click("Arco de la niebla")
	f.tt.Frame()
	f.tt.Key(0, ui.Key1)
	f.tt.Frame()
	if !hasAppTag(f.a, idA, "/done") {
		t.Fatalf("digit key when main list focused and no input active should toggle tag")
	}
}
