package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func pluginsClick(tt *ui.Tester, label string, w, h float32) error {
	if err := tt.Click(label); err == nil {
		return nil
	}
	if r, ok := tt.Find(label); ok {
		mid := ui.Point{X: w / 2, Y: h / 2}
		tt.Scroll(mid, 0, r.Y+r.H/2-mid.Y)
		tt.Frame()
	}
	return tt.Click(label)
}

func TestPluginsPageNilManager(t *testing.T) {
	a := st2cApp(t)
	a.xpi = nil
	tt := newV1Tester(t, a.pluginsView, 760, 540)
	st2cSettle(tt, 2)
	if !tt.HasText("cite") {
		t.Fatalf("进程插件没有列出：%v", tt.Texts())
	}
	if !tt.HasText("文件缺失") {
		t.Fatalf("没有状态字：%v", tt.Texts())
	}
}

func TestPluginsPageNotZoteroFile(t *testing.T) {
	a := st2cXPIApp(t)
	bad := filepath.Join(t.TempDir(), "not-plugin.txt")
	if err := os.WriteFile(bad, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return []string{bad}, nil }
	tt := newV1Tester(t, a.pluginsView, 760, 560)
	tt.Frame()
	if err := pluginsClick(tt, "从文件安装…", 760, 560); err != nil {
		t.Fatal(err)
	}
	a.imp.wg.Wait()
	drainV1UI(a)
	tt.Frame()
	if !tt.HasText("这个文件不是 Zotero 插件") {
		t.Fatalf("没有安装失败提示：%v", tt.Texts())
	}
}
