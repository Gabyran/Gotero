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
)

func TestNoInlineAppSVG(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var hits []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Clean(name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		uiAlias := ""
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if p == "github.com/egoist/mygo/ui" {
				uiAlias = "ui"
				if imp.Name != nil {
					uiAlias = imp.Name.Name
				}
			}
		}
		if uiAlias == "" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Name != uiAlias {
				return true
			}
			if sel.Sel.Name == "ParseSVG" || sel.Sel.Name == "MustParseSVG" {
				hits = append(hits, fset.Position(sel.Pos()).String()+" "+uiAlias+"."+sel.Sel.Name)
			}
			return true
		})
	}
	for _, h := range hits {
		t.Errorf("inline SVG belongs in internal/icons, not internal/app: %s", h)
	}
}
