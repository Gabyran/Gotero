package app

import (
	"context"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
)

type citedBlockingStub struct {
	citedStub
	gate chan struct{}
}

func (st *citedBlockingStub) Works(ctx context.Context, dois []string) (map[string]citations.Work, error) {
	select {
	case <-st.gate:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return st.citedStub.Works(ctx, dois)
}

func TestCitedSettingsCardLayoutAndSwitches(t *testing.T) {
	fx := newCitedApp(t, nil, &citedStub{})
	tt := newV1Tester(t, func() {
		fx.a.useTheme()
		fx.a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(fx.a.settingsCited)
			})
		})
	}, 760, 900)
	tt.Frame()

	for _, want := range []string{
		"怎么查",
		"同时看 Crossref",
		"全部更新",
		"更新整个文库",
		"立即更新全部",
		"查过的会记住 30 天，过期了自己悄悄更新。断网不会弹错，列里显示「—」",
	} {
		if !tt.HasText(want) {
			t.Fatalf("cited settings missing %q: %v", want, tt.Texts())
		}
	}

	if !fx.a.citedCrossrefOn() {
		t.Fatal("crossref should default to true")
	}
	if err := tt.Click("同时看 Crossref"); err != nil {
		t.Fatalf("click crossref label: %v", err)
	}
	tt.Frame()
	if fx.a.citedCrossrefOn() {
		t.Fatal("crossref switch did not turn off on label click")
	}
	if got := fx.a.st.Pref(prefCitedCrossref, ""); got != "false" {
		t.Fatalf("prefCitedCrossref = %q, want %q", got, "false")
	}
	if err := tt.Click("同时看 Crossref"); err != nil {
		t.Fatalf("click crossref label again: %v", err)
	}
	tt.Frame()
	if !fx.a.citedCrossrefOn() {
		t.Fatal("crossref switch did not turn back on on label click")
	}
	if got := fx.a.st.Pref(prefCitedCrossref, ""); got != "true" {
		t.Fatalf("prefCitedCrossref = %q, want %q", got, "true")
	}
}

func TestCitedSettingsBatchProgressStates(t *testing.T) {
	stub := &citedBlockingStub{gate: make(chan struct{})}
	fx := newCitedApp(t, nil, stub)
	setDOI(t, fx.a, fx.item["ITEMAAAA"], "10.1000/a")
	setDOI(t, fx.a, fx.item["ITEMBBBB"], "10.1000/b")
	fx.a.reload()

	tt := newV1Tester(t, func() {
		fx.a.useTheme()
		fx.a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(fx.a.settingsCited)
			})
		})
	}, 760, 560)
	tt.Frame()

	if err := tt.Click("立即更新全部"); err != nil {
		t.Fatalf("click update all: %v", err)
	}
	tt.Frame()

	if !tt.HasText("正在更新：") || !tt.HasText("停下来") {
		t.Fatalf("expected running progress UI, got: %v", tt.Texts())
	}

	if err := tt.Click("停下来"); err != nil {
		t.Fatalf("click stop: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainV1UI(fx.a)
		tt.Frame()
		if tt.HasText("再更新一遍") {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !tt.HasText("停下了：") || !tt.HasText("再更新一遍") {
		t.Fatalf("expected paused state UI, got: %v", tt.Texts())
	}
}
