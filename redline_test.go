package main

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	redlineMygo = "github.com/egoist/mygo"
	redlineUI   = "github.com/egoist/mygo/ui"
)

var (
	redlineMygoBytes = []byte(redlineMygo)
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
	t.Parallel()
	var paths []string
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
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	ch := make(chan string, len(paths))
	for _, p := range paths {
		ch <- p
	}
	close(ch)
	var (
		mu      sync.Mutex
		hits    []string
		scanErr error
		wg      sync.WaitGroup
	)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fset := token.NewFileSet()
			for path := range ch {
				raw, rerr := os.ReadFile(path)
				if rerr != nil {
					mu.Lock()
					if scanErr == nil {
						scanErr = rerr
					}
					mu.Unlock()
					return
				}
				if !bytes.Contains(raw, redlineMygoBytes) {
					continue
				}
				f, perr := parser.ParseFile(fset, path, raw, parser.SkipObjectResolution)
				if perr != nil {
					mu.Lock()
					if scanErr == nil {
						scanErr = perr
					}
					mu.Unlock()
					return
				}
				if h := redlineScan(fset, f); len(h) > 0 {
					mu.Lock()
					hits = append(hits, h...)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	if scanErr != nil {
		t.Fatal(scanErr)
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

func f(w *m.Window) {
	w.NewWebView(m.WebViewOptions{})
	m.NewWindow(m.WindowOptions{Title: "ok", Hidden: true, URL: "/"})
	ui.WebView(nil)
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

var mdLinkRe = regexp.MustCompile(`\[[^\]]+\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)

func TestNoADRorPRDDocsSystem(t *testing.T) {
	retired := []string{
		"docs/adr",
		"docs/prd",
		"docs/README.md",
		"internal/doccheck",
	}
	for _, p := range retired {
		_, err := os.Stat(filepath.FromSlash(p))
		if err == nil {
			t.Errorf("%s 仍存在：文档系统已退役，请以测试与 PR 记录行为", p)
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stat %s: %v", p, err)
		}
	}
}

func TestAgentsMDConcise(t *testing.T) {
	raw, err := os.ReadFile("AGENTS.md")
	if err != nil {
		t.Fatalf("读取 AGENTS.md 失败: %v", err)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Count(text, "\n")
	if len(text) > 0 && !strings.HasSuffix(text, "\n") {
		lines++
	}
	if lines == 0 || lines > 60 {
		t.Errorf("AGENTS.md 行数为 %d，须保持 <= 60 行", lines)
	}
	for _, banned := range []string{"docs/adr", "docs/prd", "doccheck"} {
		if strings.Contains(text, banned) {
			t.Errorf("AGENTS.md 不得包含已退役文档系统字样 %q", banned)
		}
	}
}

func TestNoCodeCommentsPolicyStated(t *testing.T) {
	targets := []string{
		"AGENTS.md",
		".github/PULL_REQUEST_TEMPLATE.md",
	}
	for _, path := range targets {
		raw, err := os.ReadFile(filepath.FromSlash(path))
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", path, err)
		}
		text := string(raw)
		for _, required := range []string{"禁止编写代码注释", "//go:"} {
			if !strings.Contains(text, required) {
				t.Errorf("%s 缺少零代码注释铁律声明 %q", path, required)
			}
		}
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "redline_test.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("解析 redline_test.go 失败: %v", err)
	}
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if !strings.HasPrefix(c.Text, "//go:") {
				t.Errorf("redline_test.go 不得包含非指令代码注释: %s (%s)", fset.Position(c.Pos()), c.Text)
			}
		}
	}
}

func TestRepoMarkdownPathRefsExist(t *testing.T) {
	files := []string{
		"AGENTS.md",
		"README.md",
		"README.en.md",
		"CONTRIBUTING.md",
	}
	retiredPrefixes := []string{"docs/adr/", "docs/prd/"}
	for _, mdFile := range files {
		raw, err := os.ReadFile(mdFile)
		if err != nil {
			t.Errorf("读取 %s 失败: %v", mdFile, err)
			continue
		}
		for _, target := range extractMarkdownLocalTargets(string(raw)) {
			resolved := filepath.Join(filepath.Dir(mdFile), filepath.FromSlash(target))
			slashPath := filepath.ToSlash(resolved)
			if slashPath == "docs/README.md" || slashPath == "docs/adr" || slashPath == "docs/prd" {
				t.Errorf("%s 仍链接到已退役文档路径 %q", mdFile, target)
				continue
			}
			retiredHit := false
			for _, prefix := range retiredPrefixes {
				if strings.HasPrefix(slashPath, prefix) {
					t.Errorf("%s 仍链接到已退役文档路径 %q", mdFile, target)
					retiredHit = true
					break
				}
			}
			if retiredHit {
				continue
			}
			if _, err := os.Stat(resolved); err != nil {
				t.Errorf("%s 存在失效本地路径链接 %q（解析为 %s）: %v", mdFile, target, resolved, err)
			}
		}
	}
}

func extractMarkdownLocalTargets(markdown string) []string {
	var out []string
	inFence := false
	for _, line := range strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, m := range mdLinkRe.FindAllStringSubmatch(line, -1) {
			target := strings.TrimSpace(m[1])
			target = strings.TrimSuffix(strings.TrimPrefix(target, "<"), ">")
			if target == "" ||
				strings.HasPrefix(target, "http://") ||
				strings.HasPrefix(target, "https://") ||
				strings.HasPrefix(target, "mailto:") ||
				strings.HasPrefix(target, "#") {
				continue
			}
			if i := strings.IndexAny(target, "#?"); i >= 0 {
				target = target[:i]
			}
			if target == "" {
				continue
			}
			out = append(out, target)
		}
	}
	return out
}

const (
	spacingStylePath = "github.com/egoist/mygo/style"
	spacingDir       = "internal/app"
	spacingFile      = "internal/app/spacing.go"
)

var (
	spacingCalls = map[string]bool{
		"Gap": true, "GapX": true, "GapY": true, "Padding": true, "Margin": true, "MarginBottom": true,
	}
	spacingPassThrough = map[string]bool{"Pad": true, "float32": true, "float64": true, "min": true, "max": true}

	spacingExemptFiles = map[string]string{
		"flow_blocks.go":   "重排正文的排版随字号和行高走",
		"motion_select.go": "逐像素照 MyGo 自带的 ui.Select",
	}
)

func TestSpacingUsesTokens(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join(spacingDir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	scanned := 0
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") || spacingExemptFiles[filepath.Base(path)] != "" {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		scanned++
		for _, hit := range spacingScan(fset, f) {
			t.Errorf("间距写死了数字，改用 %s 里的 space* 常量：%s", spacingFile, hit)
		}
	}
	if scanned < 100 {
		t.Fatalf("只扫到 %d 个界面文件，目录可能搬了", scanned)
	}
	for name := range spacingExemptFiles {
		if _, err := os.Stat(filepath.Join(spacingDir, name)); err != nil {
			t.Errorf("豁免名单里的 %s 已经不在了，请删掉：%v", name, err)
		}
	}
}

func spacingScan(fset *token.FileSet, f *ast.File) []string {
	styleName := ""
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == spacingStylePath {
			styleName = "style"
			if imp.Name != nil {
				styleName = imp.Name.Name
			}
		}
	}
	if styleName == "" {
		return nil
	}
	var hits []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !spacingCalls[sel.Sel.Name] {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != styleName {
			return true
		}
		for _, arg := range call.Args {
			if lit := spacingLiteral(arg); lit != "" {
				hits = append(hits, fset.Position(call.Pos()).String()+" "+sel.Sel.Name+" 用了 "+lit)
			}
		}
		return true
	})
	return hits
}

func spacingLiteral(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.BasicLit:
		if v, err := strconv.ParseFloat(x.Value, 64); err != nil || v != 0 {
			return x.Value
		}
	case *ast.ParenExpr:
		return spacingLiteral(x.X)
	case *ast.UnaryExpr:
		return spacingLiteral(x.X)
	case *ast.BinaryExpr:
		if (x.Op == token.MUL || x.Op == token.QUO) && (spacingScalable(x.X) || spacingScalable(x.Y)) {
			return ""
		}
		if lit := spacingLiteral(x.X); lit != "" {
			return lit
		}
		return spacingLiteral(x.Y)
	case *ast.CallExpr:
		name := ""
		switch fn := x.Fun.(type) {
		case *ast.Ident:
			name = fn.Name
		case *ast.SelectorExpr:
			name = fn.Sel.Name
		}
		if spacingPassThrough[name] {
			for _, arg := range x.Args {
				if lit := spacingLiteral(arg); lit != "" {
					return lit
				}
			}
		}
	}
	return ""
}

func spacingScalable(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return strings.HasPrefix(x.Name, "space") || x.Name == "fontSize"
	case *ast.SelectorExpr:
		return x.Sel.Name == "fontSize"
	}
	return false
}

func TestSpacingScanCatchesLiterals(t *testing.T) {
	const bad = `package x

import s "github.com/egoist/mygo/style"

func f(depth int) {
	_ = s.Gap(6)
	_ = s.Padding(0, spaceGroup, 0, 10)
	_ = s.Margin(0, 0, 0, -5)
	_ = s.Padding(4+float32(depth)*10, 0)
	_ = s.Margin(s.Pad(0, 6, 0, 0))
	_ = s.GapX(float32(8))
	_ = s.Padding(spaceTight + 1)
}
`
	const badPlainImport = `package x

import "github.com/egoist/mygo/style"

func f() { _ = style.Gap(8) }
`
	const good = `package x

import s "github.com/egoist/mygo/style"

func f(depth int, v struct{ fontSize float32 }) {
	_ = s.Gap(0)
	_ = s.Gap(spaceGroup)
	_ = s.Padding(2*spaceTight, spaceInset+spaceSection)
	_ = s.Margin(0, 0, 0, -spaceTight)
	_ = s.Padding(0, 0, 0, spaceGroup+float32(depth)*spacePair)
	_ = s.MarginBottom(v.fontSize * 0.8)
	_ = s.Width(37)
	_ = other.Gap(6)
}
`
	for _, tc := range []struct {
		name, src string
		want      int
	}{
		{"别名引入", bad, 7},
		{"原名引入", badPlainImport, 1},
		{"用常量", good, 0},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", tc.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := spacingScan(fset, f); len(got) != tc.want {
			t.Errorf("%s：抓到 %d 处，应为 %d 处：%v", tc.name, len(got), tc.want, got)
		}
	}
}

func TestSpacingScale(t *testing.T) {
	want := map[string]string{
		"spaceLine": "1", "spaceHair": "2", "spaceTight": "4", "spaceGroup": "8", "spacePair": "12",
		"spaceInset": "16", "spaceEdge": "20", "spaceSection": "24", "spaceZone": "32", "spaceBreath": "48",
	}
	f, err := parser.ParseFile(token.NewFileSet(), spacingFile, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("缺间距标尺：%v", err)
	}
	got := map[string]string{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if i < len(vs.Values) {
					if lit, ok := vs.Values[i].(*ast.BasicLit); ok {
						got[name.Name] = lit.Value
					}
				}
			}
		}
	}
	for name, v := range want {
		if got[name] != v {
			t.Errorf("%s = %q，应为 %s", name, got[name], v)
		}
	}
	for name, v := range got {
		if want[name] == "" {
			t.Errorf("标尺多出一档 %s = %s", name, v)
		}
	}
}
