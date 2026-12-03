package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	redlineMygo = "github.com/egoist/mygo"
	redlineUI   = "github.com/egoist/mygo/ui"
)

var (
	redlineMygoNames = map[string]bool{
		"NewWebView": true, "WebView": true, "WebViewOptions": true,
		"WebViewAvailable": true, "SetFrontend": true,
	}
	redlineUINames = map[string]bool{"WebView": true, "NativeWebView": true}
	redlineMethods = map[string]bool{
		"NewWebView": true, "LoadURL": true, "LoadHTML": true, "SetFrontend": true,
	}
	redlineWindowKeys = map[string]bool{"URL": true, "Hidden": true, "Page": true}
)

func TestNoWebViewOrHiddenWindow(t *testing.T) {
	fset := token.NewFileSet()
	var hits []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "third_party", "node_modules", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		hits = append(hits, redlineScan(fset, f)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		t.Errorf("红线：Gotero 不加 WebView、不开隐藏窗口或网页窗口：%s", h)
	}
}

func redlineScan(fset *token.FileSet, f *ast.File) []string {
	mygoName, uiName := "", ""
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := ""
		if imp.Name != nil {
			name = imp.Name.Name
		}
		switch p {
		case redlineMygo:
			if name == "" {
				name = "mygo"
			}
			mygoName = name
		case redlineUI:
			if name == "" {
				name = "ui"
			}
			uiName = name
		}
	}
	if mygoName == "" && uiName == "" {
		return nil
	}
	var hits []string
	hit := func(n ast.Node, what string) {
		hits = append(hits, fset.Position(n.Pos()).String()+" "+what)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok {
				if mygoName != "" && id.Name == mygoName && redlineMygoNames[x.Sel.Name] {
					hit(x, mygoName+"."+x.Sel.Name)
					return true
				}
				if uiName != "" && id.Name == uiName && redlineUINames[x.Sel.Name] {
					hit(x, uiName+"."+x.Sel.Name)
					return true
				}
			}
			if mygoName != "" && redlineMethods[x.Sel.Name] {
				hit(x, "."+x.Sel.Name)
			}
		case *ast.CompositeLit:
			sel, ok := x.Type.(*ast.SelectorExpr)
			if !ok || mygoName == "" {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Name != mygoName {
				return true
			}
			if sel.Sel.Name != "WindowOptions" && sel.Sel.Name != "FlyoutOptions" {
				return true
			}
			for _, el := range x.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if k, ok := kv.Key.(*ast.Ident); ok && redlineWindowKeys[k.Name] {
					hit(kv, mygoName+"."+sel.Sel.Name+"{"+k.Name+": …}")
				}
			}
		}
		return true
	})
	return hits
}

func TestRedlineScanCatchesViolations(t *testing.T) {
	src := `package x

import (
	m "github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func f(w *m.Window, c *ui.Context) {
	w.NewWebView(m.WebViewOptions{})
	m.NewWindow(m.WindowOptions{Title: "ok", Hidden: true, URL: "/"})
	ui.WebView(c, nil)
	w.Page().LoadURL("https://example.com")
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	hits := redlineScan(fset, f)
	want := []string{".NewWebView", "m.WebViewOptions", "{Hidden: …}", "{URL: …}", "ui.WebView", ".LoadURL"}
	joined := strings.Join(hits, "\n")
	for _, w := range want {
		if !strings.Contains(joined, w) {
			t.Errorf("redline scan missed %q in:\n%s", w, joined)
		}
	}
	clean := `package x

import "github.com/egoist/mygo"

func f() { mygo.NewWindow(mygo.WindowOptions{Title: "设置", Width: 600}) }
`
	f, err = parser.ParseFile(fset, "y.go", clean, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if hits := redlineScan(fset, f); len(hits) != 0 {
		t.Errorf("false positives: %v", hits)
	}
}
