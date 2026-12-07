//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func testerHasExact(tt *ui.Tester, want string) bool {
	for _, s := range tt.Texts() {
		if s == want {
			return true
		}
	}
	return false
}

func TestAttachmentFilenamesPrefDisplay(t *testing.T) {
	f := newLibFixture(t)
	if f.a.showAttachmentFilenames() {
		t.Fatal("showAttachmentFilenames defaults to false")
	}
	if got := f.a.st.Pref(prefShowAttachmentFilenames, ""); got != "" {
		t.Fatalf("pref written before any change: %q", got)
	}
	book, att := f.item["ITEMAAAA"], f.item["ATTAAAAA"]
	f.a.rows.Open.Add(book)
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.tt.Frame()
	if f.a.detail == nil || f.a.detail.ID != book {
		t.Fatalf("book not selected: %+v", f.a.detail)
	}
	if !testerHasExact(f.tt, "Arco de la niebla.pdf") || testerHasExact(f.tt, "arde.pdf") {
		t.Fatalf("attachment title not shown by default: %v", f.tt.Texts())
	}
	d, err := f.a.st.Detail(book)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range d.Attachments {
		if c.ID == att && c.File != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("detail attachment lacks its file path: %+v", d.Attachments)
	}

	set := ui.NewTester(f.a.settingsView, 760, 900)
	set.Frame()
	if err := set.Click("在条目列表中显示附件文件名"); err != nil {
		t.Fatal(err)
	}
	set.Frame()
	if got := f.a.st.Pref(prefShowAttachmentFilenames, ""); got != "true" {
		t.Fatalf("pref after clicking the box = %q", got)
	}
	if !f.a.showAttachmentFilenames() {
		t.Fatal("helper does not see the new pref")
	}
	f.tt.Frame()
	if !testerHasExact(f.tt, "arde.pdf") || testerHasExact(f.tt, "Arco de la niebla.pdf") {
		t.Fatalf("filename not shown after enabling: %v", f.tt.Texts())
	}

	f.reopen()
	f.a.rows.Open.Add(book)
	f.tt.Frame()
	if !testerHasExact(f.tt, "arde.pdf") || testerHasExact(f.tt, "Arco de la niebla.pdf") {
		t.Fatalf("filename not restored after reopen: %v", f.tt.Texts())
	}

	set = ui.NewTester(f.a.settingsView, 760, 900)
	set.Frame()
	if err := set.Click("在条目列表中显示附件文件名"); err != nil {
		t.Fatal(err)
	}
	set.Frame()
	if got := f.a.st.Pref(prefShowAttachmentFilenames, ""); got != "false" {
		t.Fatalf("pref after unchecking = %q", got)
	}
	f.a.rows.Open.Add(book)
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.tt.Frame()
	if !testerHasExact(f.tt, "Arco de la niebla.pdf") || testerHasExact(f.tt, "arde.pdf") {
		t.Fatalf("title not restored after disabling: %v", f.tt.Texts())
	}
}
