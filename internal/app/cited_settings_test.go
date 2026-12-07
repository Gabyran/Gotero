//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
)

type citedBlockingStub struct {
	citedStub
	gate chan struct{}
}

func (s *citedBlockingStub) Works(ctx context.Context, dois []string) (map[string]citations.Work, error) {
	select {
	case <-s.gate:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.citedStub.Works(ctx, dois)
}

func TestCitedSettingsCardLayoutAndSwitches(t *testing.T) {
	fx := newCitedApp(t, nil, &citedStub{})
	fx.a.set.pane = paneCited

	st := ui.NewTester(fx.a.settingsView, 760, 900)
	st.Frame()

	for _, want := range []string{
		"被引次数",
		"每篇被引用了多少次，自动查好放进列表。",
		"启用 被引次数",
		"在列表里长这样",
		"同时看 Crossref",
		"全部更新",
		"更新整个文库",
		"立即更新全部",
		"查过的会记住 30 天，过期了自己悄悄更新。断网不会弹错，列里显示「—」",
	} {
		if !st.HasText(want) {
			t.Fatalf("cited settings missing %q: %v", want, st.Texts())
		}
	}

	if !fx.a.citedCrossrefOn() {
		t.Fatal("crossref should default to true")
	}
	if err := st.Click("同时看 Crossref"); err != nil {
		t.Fatalf("click crossref label: %v", err)
	}
	st.Frame()
	if fx.a.citedCrossrefOn() {
		t.Fatal("crossref switch did not turn off on label click")
	}
	if got := fx.a.st.Pref(prefCitedCrossref, ""); got != "false" {
		t.Fatalf("prefCitedCrossref = %q, want %q", got, "false")
	}
	if err := st.Click("同时看 Crossref"); err != nil {
		t.Fatalf("click crossref label again: %v", err)
	}
	st.Frame()
	if !fx.a.citedCrossrefOn() {
		t.Fatal("crossref switch did not turn back on on label click")
	}
	if got := fx.a.st.Pref(prefCitedCrossref, ""); got != "true" {
		t.Fatalf("prefCitedCrossref = %q, want %q", got, "true")
	}

	if err := st.Click("启用 被引次数"); err != nil {
		t.Fatalf("click cited-on label: %v", err)
	}
	st.Frame()
	if fx.a.citedOn() {
		t.Fatal("cited-on switch did not turn off")
	}
	if got := fx.a.st.Pref(prefCitedOn, ""); got != "false" {
		t.Fatalf("prefCitedOn = %q, want %q", got, "false")
	}
}

func TestCitedSettingsBatchProgressStates(t *testing.T) {
	stub := &citedBlockingStub{gate: make(chan struct{})}
	fx := newCitedApp(t, nil, stub)
	setDOI(t, fx.a, fx.item["ITEMAAAA"], "10.1000/a")
	setDOI(t, fx.a, fx.item["ITEMBBBB"], "10.1000/b")
	fx.a.reload()
	fx.a.set.pane = paneCited

	st := ui.NewTester(fx.a.settingsView, 760, 560)
	st.Frame()

	if err := st.Click("立即更新全部"); err != nil {
		t.Fatalf("click update all: %v", err)
	}
	st.Frame()

	if !st.HasText("正在更新：") || !st.HasText("停下来") {
		t.Fatalf("expected running progress UI, got: %v", st.Texts())
	}

	if err := st.Click("停下来"); err != nil {
		t.Fatalf("click stop: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st.Frame()
		if st.HasText("再更新一遍") {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !st.HasText("停下了：") || !st.HasText("再更新一遍") {
		t.Fatalf("expected paused state UI, got: %v", st.Texts())
	}
}
