//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
)

func addVersionAttachment(t *testing.T, a *App, parent, title, filename string, pages int) int64 {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "attachment", ParentItem: parent, Title: title,
		LinkMode: "imported_file", ContentType: "application/pdf", Filename: filename,
	}})
	if err != nil {
		t.Fatal(err)
	}
	id := itemID(t, a.st, saved[0].Key)
	if pages > 0 {
		if err := a.st.Exec(`INSERT OR REPLACE INTO fulltext_doc(item, total_pages) VALUES(?,?)`, id, pages); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func versionsApp(t *testing.T) (*App, *ui.Tester, int64, int64) {
	t.Helper()
	a, ids := tabsApp(t, 1)
	second := addVersionAttachment(t, a, "ITEM0001", "Segunda edición", "segunda.pdf", 42)
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		r := demoReaderFor(t, a.st, tab.key, 12, nil)
		r.attachments = a.readerAttachments(tab.key)
		r.opts.Attachments = r.attachments
		r.opts.OnSwitchAttachment = a.switchTabAttachment
		return r, nil
	}
	tt := ui.NewTester(a.rootView, 1240, 800)
	settle(tt, 4)
	a.openTab(ids[0])
	settle(tt, 16)
	return a, tt, ids[0], second
}

func TestReaderAttachmentVersionsListAndSwitch(t *testing.T) {
	a, tt, _, second := versionsApp(t)
	cur := a.tabs().cur
	if cur == nil || cur.r == nil || len(cur.r.attachments) != 2 {
		t.Fatalf("attachments = %+v", cur)
	}
	if _, ok := tt.Find("切换附件版本"); !ok {
		t.Fatalf("no version dropdown: %v", tt.Texts())
	}
	labels := map[string]bool{}
	for _, it := range cur.r.attachments {
		labels[readerAttachLabel(it)] = true
	}
	if !labels["Segunda edición · PDF · 42 页"] {
		t.Fatalf("labels = %v", labels)
	}
	if err := tt.Click("切换附件版本"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("42 页") {
		t.Fatalf("menu has no page count: %v", tt.Texts())
	}
	shot(t, tt, "reader-attachment-versions-menu.png")
	if err := tt.Click("Segunda edición · PDF · 42 页"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 10)
	if cur.att != second || cur.key == "" || cur.r == nil {
		t.Fatalf("tab after switch = %+v", cur)
	}
	if a.tabs().cur != cur || a.tabIndex(cur) < 0 {
		t.Fatal("switch left the current tab")
	}
	shot(t, tt, "reader-attachment-versions.png")
}

func TestReaderAttachmentSwitchKeepsPositions(t *testing.T) {
	a, tt, first, second := versionsApp(t)
	secondKey, err := a.st.ItemKey(second)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveViewState(context.Background(), secondKey, []byte(`{"pageIndex":3,"scale":"page-width"}`)); err != nil {
		t.Fatal(err)
	}
	cur := a.tabs().cur
	cur.r.jumpTo(4)
	a.switchTabAttachment(second)
	if cur.att != second {
		t.Fatalf("tab att = %d", cur.att)
	}
	if cur.r == nil || cur.r.pending == nil || cur.r.pending.page != 3 {
		t.Fatalf("second attachment position = %+v", cur.r)
	}
	settle(tt, 8)
	a.switchTabAttachment(first)
	if cur.att != first {
		t.Fatalf("tab att back = %d", cur.att)
	}
	if cur.r == nil || cur.r.pending == nil || cur.r.pending.page < 3 {
		t.Fatalf("first attachment position lost: %+v", cur.r)
	}
}

func TestReaderAttachmentDropdownHiddenForSingle(t *testing.T) {
	a, ids := tabsApp(t, 1)
	tt := ui.NewTester(a.rootView, 1240, 800)
	settle(tt, 4)
	a.openTab(ids[0])
	settle(tt, 16)
	if _, ok := tt.Find("切换附件版本"); ok {
		t.Fatalf("dropdown shown with a single attachment: %v", tt.Texts())
	}
}

func TestAttachmentLabelFallsBackToFileName(t *testing.T) {
	it := readerAttachItem{Key: "ATT00009", Title: "a.pdf", Kind: "EPUB", Pages: 0}
	if got := readerAttachLabel(it); strings.Contains(got, "页") {
		t.Fatalf("label = %q", got)
	}
	if got := humanSize(1536); got != "1.5 KB" {
		t.Fatalf("size = %q", got)
	}
}
