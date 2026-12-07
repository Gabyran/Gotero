package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"gotero/internal/i18n"
	"gotero/internal/jrank"
	"gotero/internal/langtr"
	"gotero/internal/store"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestApplyLanguageRebuildsLangScope(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	a := newV1App(t)
	a.sig().cur.Set(scope{kind: "lib", id: store.CollAll, name: tr(libName)})
	built := 0
	clicks := ui.NewSignal(0)
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			built++
			ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(12)).Children(func() {
				ui.Text(tr("外观"))
				ui.Text(func() string { return a.sig().cur.Get().name })
				ui.Button(tr("取消")).OnClick(func() { clicks.Set(clicks.Peek() + 1) })
				ui.Text(func() string { return strconv.Itoa(clicks.Get()) })
			})
		})
	}, 400, 300)
	tt.Frame()
	if !tt.HasText("外观") || !tt.HasText(tr(libName)) || built != 1 {
		t.Fatalf("zh render: built=%d texts=%v", built, tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if built != 1 || !tt.HasText("1") {
		t.Fatalf("a signal write rebuilt the language scope: built=%d texts=%v", built, tt.Texts())
	}

	if err := a.setUILanguage(i18n.EnUS); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefUILanguage, ""); got != i18n.EnUS {
		t.Fatalf("language pref %q", got)
	}
	if built != 2 {
		t.Fatalf("language scope built %d times after one switch, want 2", built)
	}
	if got := a.sig().cur.Peek().name; got != "My Library" {
		t.Fatalf("scope name %q, want My Library", got)
	}
	for _, want := range []string{"Appearance", "My Library", "Cancel", "1"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q after switching to en-US: %v", want, tt.Texts())
		}
	}
	if tt.HasText("外观") {
		t.Fatalf("zh text survived the switch: %v", tt.Texts())
	}

	if err := a.setUILanguage(i18n.EnUS); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Appearance") {
		t.Fatalf("texts after a repeated switch: %v", tt.Texts())
	}
}

func TestAppTrCallsCoveredInEnUSCatalog(t *testing.T) {
	cat := i18n.CatalogFor(i18n.EnUS)
	hasHan := func(s string) bool {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				return true
			}
		}
		return false
	}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	missing := map[string][]string{}

	checkKey := func(where, key string) {
		if key == "" || (!hasHan(key) && key != "：") {
			return
		}
		if !cat.Has(key) {
			missing[key] = append(missing[key], where)
		}
	}

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(".", name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			id, ok := call.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			pos := fset.Position(call.Pos()).String()
			switch id.Name {
			case "tr", "trf":
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				if val, err := strconv.Unquote(lit.Value); err == nil {
					checkKey(pos, val)
				}
			case "trCtx":
				if len(call.Args) < 2 {
					return true
				}
				litCtx, ok1 := call.Args[0].(*ast.BasicLit)
				litMsg, ok2 := call.Args[1].(*ast.BasicLit)
				if !ok1 || !ok2 || litCtx.Kind != token.STRING || litMsg.Kind != token.STRING {
					return true
				}
				ctxVal, err1 := strconv.Unquote(litCtx.Value)
				msgVal, err2 := strconv.Unquote(litMsg.Value)
				if err1 == nil && err2 == nil {
					if !cat.Has(ctxVal+"\x04"+msgVal) && !cat.Has(msgVal) {
						checkKey(pos, ctxVal+"\x04"+msgVal)
					}
				}
			}
			return true
		})
	}

	for _, ap := range accentPresets {
		checkKey("accentPresets:"+ap.Key, ap.Label)
	}
	for _, sp := range jrank.Specs() {
		checkKey("jrank.Specs:"+sp.Key, sp.Title())
	}
	for _, tg := range langtr.Targets() {
		checkKey("langtr.Targets:"+tg.Code, tg.Name)
	}

	for k, locs := range missing {
		t.Errorf("missing en-US translation for %q (used at %s)", k, locs[0])
	}
}
