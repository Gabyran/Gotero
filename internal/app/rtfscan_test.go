package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/rtfscan"
)

func rtfScanInput(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "输入.rtf")
	content := "{\\rtf1\\ansi\\ansicpg1252\\deff0 {\\fonttbl{\\f0\\fcharset0 Times;}}\n" + body + "\n}"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func openRTFScanTest(t *testing.T, a *App, in, out string) *ui.Tester {
	t.Helper()
	if err := a.st.SetPref(prefRTFScanInput, in); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefRTFScanOutput, out); err != nil {
		t.Fatal(err)
	}
	a.openRTFScan()
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	return tt
}

func recordRTFDoc(a *App, got *[]string) {
	a.imp.rtfDoc = func(ctx context.Context, styleID, locale, displayAs string, items []map[string]any, citations []rtfscan.Citation, keys map[string]string, note bool, content string) (string, error) {
		if len(items) == 0 || len(keys) == 0 {
			return "", nil
		}
		*got = append(*got, styleID+"|"+locale+"|"+displayAs)
		return rtfscan.ReplaceCitations(content, citations, &rtfTestRenderer{}, rtfscan.FormatOptions{DisplayAs: displayAs})
	}
}

type rtfTestRenderer struct{}

func (r *rtfTestRenderer) NoteStyle() bool { return false }

func (r *rtfTestRenderer) Citation(c rtfscan.Citation) (string, error) {
	return "(" + strings.Join(c.Strings, "; ") + ")", nil
}

func (r *rtfTestRenderer) Bibliography() (string, error) {
	return "{\\rtf 参考文献条目。\\\r\n}", nil
}

func TestRTFScanMapsCitationAndWritesRTF(t *testing.T) {
	a, _ := freshApp(t)
	addBook(t, a, "测试图书甲", "Smith", "2009")
	in := rtfScanInput(t, `正文 \{Smith, 2009\} 结尾`)
	out := filepath.Join(t.TempDir(), "输出.rtf")
	var calls []string
	recordRTFDoc(a, &calls)
	tt := openRTFScanTest(t, a, in, out)
	if !tt.HasText("RTF 扫描") {
		t.Fatalf("dialog not shown: %v", tt.Texts())
	}
	for _, want := range []string{"输入文件：", "输出文件：", "{Smith, 2009}"} {
		if !tt.HasText(want) {
			t.Fatalf("intro lacks %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("下一步"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if a.rtf.step != rtfStepCitations {
		t.Fatalf("step = %d", a.rtf.step)
	}
	if len(a.rtf.maps) != 1 || a.rtf.maps[0].kind != rtfScanMapped {
		t.Fatalf("maps = %+v", a.rtf.maps)
	}
	if a.rtf.maps[0].id == 0 || a.rtf.links["Smith, 2009"] != a.rtf.maps[0].id {
		t.Fatalf("links = %v", a.rtf.links)
	}
	if !tt.HasText("已映射的引注") || !tt.HasText("测试图书甲") {
		t.Fatalf("citation list = %v", tt.Texts())
	}
	if err := tt.Click("下一步"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if a.rtf.step != rtfStepStyle {
		t.Fatalf("step = %d", a.rtf.step)
	}
	if !tt.HasText("参考文献样式:") {
		t.Fatalf("style page = %v", tt.Texts())
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	a.settle()
	tt.Frame()
	if len(calls) != 1 {
		t.Fatalf("format calls = %v", calls)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	decoded := rtfscan.Decode(string(raw))
	if !strings.Contains(decoded, "正文 (Smith, 2009) 结尾") {
		t.Fatalf("output body = %q", decoded)
	}
	if !strings.Contains(decoded, "参考文献条目。") {
		t.Fatalf("output lacks a bibliography: %q", decoded)
	}
	if strings.Index(decoded, "参考文献条目。") < strings.Index(decoded, "(Smith, 2009)") {
		t.Fatalf("bibliography before the citation: %q", decoded)
	}
	if a.rtf.step != rtfStepDone {
		t.Fatalf("step = %d", a.rtf.step)
	}
	if !tt.HasText("RTF 扫描完成") {
		t.Fatalf("done page = %v", tt.Texts())
	}
}

func TestRTFScanWithoutCitationsCopiesDocument(t *testing.T) {
	a, _ := freshApp(t)
	in := rtfScanInput(t, `正文没有引注\{这里不是引注\}结尾`)
	out := filepath.Join(t.TempDir(), "输出.rtf")
	tt := openRTFScanTest(t, a, in, out)
	if err := tt.Click("下一步"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if len(a.rtf.maps) != 0 {
		t.Fatalf("maps = %+v", a.rtf.maps)
	}
	if !a.rtfMappingDone() {
		t.Fatal("nothing to map but cannot advance")
	}
	if err := tt.Click("下一步"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	a.settle()
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	decoded := rtfscan.Decode(string(raw))
	if !strings.Contains(decoded, `正文没有引注\{这里不是引注\}结尾`) {
		t.Fatalf("document changed: %q", decoded)
	}
}
