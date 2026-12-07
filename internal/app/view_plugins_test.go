//go:build mygo_v0_pending

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestPluginsPageNilManager(t *testing.T) {
	a, _ := freshApp(t)
	a.xpi = nil
	tt := ui.NewTester(a.pluginsView, 760, 540)
	settle(tt, 2)
	if !tt.HasText("cite") {
		t.Fatalf("进程插件没有列出：%v", tt.Texts())
	}
	if !tt.HasText("文件缺失") {
		t.Fatalf("没有状态字：%v", tt.Texts())
	}
}

func TestPluginsPageNotZoteroFile(t *testing.T) {
	a := xpiTestApp(t)
	bad := filepath.Join(t.TempDir(), "not-plugin.txt")
	if err := os.WriteFile(bad, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return []string{bad}, nil }
	tt := ui.NewTester(a.pluginsView, 760, 1100)
	tt.Frame()
	if err := tt.Click("从文件安装…"); err != nil {
		t.Fatal(err)
	}
	a.settle()
	tt.Frame()
	if !tt.HasText("这个文件不是 Zotero 插件") {
		t.Fatalf("没有安装失败提示：%v", tt.Texts())
	}
}
