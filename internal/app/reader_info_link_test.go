//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestReaderInfoPaneFieldLinkOpensInBrowser(t *testing.T) {
	a, ids := readerInfoTabsApp(t)
	parent := itemIDByKey(t, a, "ITEM0001")
	if err := a.st.SetField(parent, "url", "https://example.org/obra"); err != nil {
		t.Fatal(err)
	}
	if err := a.st.TrashItems([]int64{parent}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.rootView, 1400, 900)
	a.openTab(ids[0])
	settle(tt, 6)
	if err := tt.Click("开/合内容窗格"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if _, ok := tt.Find("在线查看 网址"); !ok {
		t.Fatalf("info pane lacks the link button: %v", tt.Texts())
	}
	var opened []string
	a.openURL = func(u string) error {
		opened = append(opened, u)
		return nil
	}
	if err := tt.Click("在线查看 网址"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	a.openURL = nil
	if len(opened) != 1 || opened[0] != "https://example.org/obra" {
		t.Fatalf("opened %v, want the item url", opened)
	}
}
