package app

import (
	"errors"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
	"gotero/internal/store"
)

func autobibuiTime(hour, min int) time.Time {
	return time.Date(2026, 11, 9, hour, min, 0, 0, time.Local)
}

func autobibuiColls() []store.Collection {
	return []store.Collection{
		{ID: 1, Name: "毕业论文", Parent: 0},
		{ID: 2, Name: "第一章", Parent: 1},
		{ID: 3, Name: "课程作业", Parent: 0},
		{ID: 4, Name: "旧资料", Parent: 2},
	}
}

func TestAutobibShortPath(t *testing.T) {
	home := "/Users/ada"
	cases := []struct{ in, want string }{
		{"/Users/ada/Documents/毕业论文/refs.bib", "~/Documents/毕业论文/refs.bib"},
		{"/Users/ada", "~"},
		{"/Users/adam/refs.bib", "/Users/adam/refs.bib"},
		{"/Volumes/Backup/refs.bib", "/Volumes/Backup/refs.bib"},
		{"", ""},
	}
	for _, c := range cases {
		if got := autobibShortPath(c.in, home); got != c.want {
			t.Errorf("autobibShortPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := autobibShortPath("/Users/ada/refs.bib", ""); got != "/Users/ada/refs.bib" {
		t.Errorf("no home: got %q", got)
	}
}

func TestAutobibThousands(t *testing.T) {
	cases := map[int]string{
		0:       "0",
		7:       "7",
		186:     "186",
		999:     "999",
		1000:    "1,000",
		1204:    "1,204",
		1234567: "1,234,567",
	}
	for n, want := range cases {
		if got := autobibThousands(n); got != want {
			t.Errorf("autobibThousands(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestAutobibFormatLabel(t *testing.T) {
	if got := autobibFormatLabel(autobib.FormatBibTeX); got != "BibTeX" {
		t.Errorf("bibtex label = %q", got)
	}
	if got := autobibFormatLabel(autobib.FormatBibLaTeX); got != "BibLaTeX" {
		t.Errorf("biblatex label = %q", got)
	}
	if got := autobibFormatLabel(""); got != "BibTeX" {
		t.Errorf("empty label = %q", got)
	}
}

func TestAutobibStatusText(t *testing.T) {
	text, danger := autobibStatusText(autobibTargetState{})
	if text != "等待第一次导出" || danger {
		t.Errorf("pending = %q, danger %v", text, danger)
	}
	text, danger = autobibStatusText(autobibTargetState{done: true, count: 186, at: autobibuiTime(10, 42)})
	if text != "10:42 更新，186 条" || danger {
		t.Errorf("ok = %q, danger %v", text, danger)
	}
	text, danger = autobibStatusText(autobibTargetState{done: true, err: "写不进去：文件夹不存在"})
	if text != "写不进去：文件夹不存在" || !danger {
		t.Errorf("err = %q, danger %v", text, danger)
	}
}

func TestAutobibTargetLine(t *testing.T) {
	tg := autobib.Target{ScopeName: "毕业论文", Format: autobib.FormatBibTeX}
	text, danger := autobibTargetLine(tg, autobibTargetState{done: true, count: 1204, at: autobibuiTime(10, 42)})
	if text != "毕业论文 · BibTeX · 10:42 更新，1,204 条" || danger {
		t.Errorf("ok line = %q, danger %v", text, danger)
	}
	tg = autobib.Target{ScopeName: "我的文库", Format: autobib.FormatBibLaTeX}
	text, _ = autobibTargetLine(tg, autobibTargetState{})
	if text != "我的文库 · BibLaTeX · 等待第一次导出" {
		t.Errorf("pending line = %q", text)
	}
	tg = autobib.Target{Format: autobib.FormatBibTeX}
	text, _ = autobibTargetLine(tg, autobibTargetState{})
	if text != "我的文库 · BibTeX · 等待第一次导出" {
		t.Errorf("default scope line = %q", text)
	}
	tg = autobib.Target{ScopeName: "课程作业", Format: autobib.FormatBibTeX}
	text, danger = autobibTargetLine(tg, autobibTargetState{done: true, err: errors.New("文件夹不存在").Error()})
	if text != "课程作业 · BibTeX · 文件夹不存在" || !danger {
		t.Errorf("err line = %q, danger %v", text, danger)
	}
}

func TestAutobibScopes(t *testing.T) {
	scopes := autobibScopes(autobibuiColls())
	labels := autobibScopeLabels(scopes)
	want := []string{"我的文库", "毕业论文", "  第一章", "    旧资料", "课程作业"}
	if len(labels) != len(want) {
		t.Fatalf("labels = %v, want %v", labels, want)
	}
	for i := range want {
		if labels[i] != want[i] {
			t.Fatalf("labels = %v, want %v", labels, want)
		}
	}
	if scopes[0].id != 0 || scopes[0].name != "我的文库" {
		t.Errorf("first scope = %+v", scopes[0])
	}
	if scopes[2].id != 2 || scopes[2].name != "第一章" {
		t.Errorf("child scope = %+v", scopes[2])
	}
	if got := autobibScopePick(scopes, 2); got != 2 {
		t.Errorf("pick(2) = %d", got)
	}
	if got := autobibScopePick(scopes, 99); got != 0 {
		t.Errorf("pick(99) = %d", got)
	}
	if got := autobibScopeIndex(scopes, "  第一章"); got != 2 {
		t.Errorf("index = %d", got)
	}
	if got := autobibScopeIndex(scopes, "没有这个"); got != 0 {
		t.Errorf("missing index = %d", got)
	}
}

func TestAutobibScopesCycle(t *testing.T) {
	scopes := autobibScopes([]store.Collection{
		{ID: 1, Name: "a", Parent: 2},
		{ID: 2, Name: "b", Parent: 1},
	})
	if len(scopes) != 1 {
		t.Fatalf("scopes = %+v", scopes)
	}
}

func TestAutobibCachePaths(t *testing.T) {
	c := &autobibCache{}
	tg := autobib.Target{ID: "one", Path: "/tmp/refs.bib"}
	list := c.add(tg)
	if len(list) != 1 || !c.pathTaken("/tmp/refs.bib") {
		t.Fatalf("add: %+v", list)
	}
	if c.pathTaken("/tmp/other.bib") {
		t.Fatal("unexpected path hit")
	}
	c.record([]autobib.Result{{Target: tg, Count: 3}})
	if _, states := c.view(&App{}); !states["one"].done || states["one"].count != 3 {
		t.Fatalf("states = %+v", states)
	}
	left := c.remove("one")
	if len(left) != 0 || c.pathTaken("/tmp/refs.bib") {
		t.Fatalf("remove: %+v", left)
	}
}

func TestAutobibNewID(t *testing.T) {
	a, b := autobibNewID(), autobibNewID()
	if len(a) != 16 || len(b) != 16 {
		t.Fatalf("ids = %q, %q", a, b)
	}
	if a == b {
		t.Fatal("ids repeat")
	}
}

func TestAutobibSettingsCardUI(t *testing.T) {
	a := newV1App(t)
	autobibState.mu.Lock()
	oldTargets := append([]autobib.Target(nil), autobibState.targets...)
	oldStates := autobibState.states
	oldLoaded := autobibState.loaded
	autobibState.targets = []autobib.Target{{
		ID:        "ui-1",
		Path:      "/tmp/papers.bib",
		Format:    autobib.FormatBibTeX,
		ScopeName: "我的文库",
	}}
	autobibState.states = map[string]autobibTargetState{
		"ui-1": {done: true, count: 12, at: autobibuiTime(9, 30)},
	}
	autobibState.loaded = true
	autobibState.mu.Unlock()
	t.Cleanup(func() {
		autobibState.mu.Lock()
		autobibState.targets = oldTargets
		autobibState.states = oldStates
		autobibState.loaded = oldLoaded
		autobibState.mu.Unlock()
	})

	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(a.autobibSettings)
		})
	}, 760, 420)
	tt.Frame()
	if !tt.HasText("/tmp/papers.bib") || !tt.HasText("我的文库 · BibTeX · 09:30 更新，12 条") {
		t.Fatalf("missing target row: %v", tt.Texts())
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("还没有自动导出任务") {
		t.Fatalf("target not removed: %v", tt.Texts())
	}
}

func TestAutobibDialogWithoutWindowReturns(t *testing.T) {
	a := newV1App(t)
	done := make(chan struct{})
	go func() {
		a.openAutobibDialog(0)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("openAutobibDialog blocks when no window is open")
	}
	if autobibDlg != nil {
		t.Fatal("dialog kept as open although no window was shown")
	}
}
