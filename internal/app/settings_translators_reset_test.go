package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func writeCustomTranslator(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	body := "{\"translatorID\":\"aaaaaaaa-1111-2222-3333-444444444444\",\"label\":\"Mine\",\"translatorType\":1,\"priority\":100}\nfunction doImport() {}\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResetTranslatorsRestoresBundledCopy(t *testing.T) {
	a := prefsTestApp(t)
	dir := filepath.Join(a.dir, "translators")
	mine := writeCustomTranslator(t, dir, "Mine.js")
	junk := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(junk, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	n, err := a.resetBundledTranslatorsNow()
	if err != nil {
		t.Fatal(err)
	}
	if n < minBundledTranslators {
		t.Fatalf("重置后有 %d 个转换器，至少要 %d 个", n, minBundledTranslators)
	}
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Fatalf("自定义转换器还在：%v", err)
	}
	if _, err := os.Stat(junk); !os.IsNotExist(err) {
		t.Fatalf("目录里的其他文件还在：%v", err)
	}
	repo := a.translatorRepo()
	if repo == nil {
		t.Fatal("重置后没有转换器仓库")
	}
	if repo.Len() < minBundledTranslators {
		t.Fatalf("仓库里只有 %d 个转换器", repo.Len())
	}
	left, err := filepath.Glob(filepath.Join(a.dir, ".translators-*"))
	if err != nil || len(left) != 0 {
		t.Fatalf("留下了临时目录：%v %v", left, err)
	}
}
func TestSettingsResetTranslatorsAsksFirst(t *testing.T) {
	a, tt := settingsTester(t)
	st2cGoto(tt, a, paneAdvanced, "")
	tt.Scroll(ui.Point{X: 470, Y: 400}, 0, 400)
	st2cSettle(tt, 2)
	mine := writeCustomTranslator(t, filepath.Join(a.dir, "translators"), "Mine.js")

	if err := tt.Click("重置识别规则…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.setSig().trAsk.Peek() {
		t.Fatal("点重置没有先问确认")
	}
	if !tt.HasText("所有新增或修改过的识别规则都将丢失。") {
		t.Fatalf("确认框缺少提示：%v", tt.Texts())
	}
	if _, err := os.Stat(mine); err != nil {
		t.Fatalf("确认前就动了转换器目录：%v", err)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.setSig().trAsk.Peek() {
		t.Fatal("取消后确认框没有关闭")
	}
	if _, err := os.Stat(mine); err != nil {
		t.Fatalf("取消后转换器被删了：%v", err)
	}

	if err := tt.Click("重置识别规则…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ran := make(chan struct{})
	done := make(chan struct{})
	a.set.trRan = func() { close(ran) }
	a.set.trDone = func() { close(done) }
	if err := tt.Click("重置识别规则"); err != nil {
		t.Fatal(err)
	}
	if !a.setSig().trBusy.Peek() {
		t.Fatal("确认后没有开始重置")
	}
	<-ran
	deadline := time.After(10 * time.Second)
	for finished := false; !finished; {
		drainV1UI(a)
		select {
		case <-done:
			finished = true
		case <-deadline:
			t.Fatal("重置一直没结束")
		case <-time.After(5 * time.Millisecond):
		}
	}
	tt.Frame()
	if a.setSig().trBusy.Peek() {
		t.Fatal("重置一直没结束")
	}
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Fatalf("确认后自定义转换器还在：%v", err)
	}
	msg := a.setSig().trMsg.Peek()
	if !strings.HasSuffix(msg, "条识别规则") {
		t.Fatalf("重置结果 %q", msg)
	}
	if !tt.HasText(msg) {
		t.Fatalf("设置页没有显示 %q：%v", msg, tt.Texts())
	}
}
