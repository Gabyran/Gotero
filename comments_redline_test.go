package main

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func isAllowedGoDirectiveComment(text string) bool {
	return strings.HasPrefix(text, "//go:") ||
		strings.HasPrefix(text, "//line ") ||
		strings.HasPrefix(text, "/*line ") ||
		strings.HasPrefix(text, "// +build ")
}

func shouldSkipCommentWalkDir(relPath string, name string) bool {
	switch name {
	case ".git", "third_party", "node_modules", "testdata":
		return true
	}
	slash := filepath.ToSlash(relPath)
	switch slash {
	case "extension/dist", "extension/vendor", "web/translate":
		return true
	}
	return false
}

func offsetToLineCol(src string, offset int) (int, int) {
	line := 1
	lastNL := -1
	for i := 0; i < offset && i < len(src); i++ {
		if src[i] == '\n' {
			line++
			lastNL = i
		}
	}
	return line, offset - lastNL
}

func scanJSComments(src string) []int {
	var offsets []int
	n := len(src)
	i := 0
	if strings.HasPrefix(src, "#!") {
		for i < n && src[i] != '\n' {
			i++
		}
	}

	inTemplate := false
	canStartRegex := true
	braceDepth := 0
	var templateDepths []int

	for i < n {
		if inTemplate {
			ch := src[i]
			if ch == '\\' {
				i += 2
				continue
			}
			if ch == '`' {
				inTemplate = false
				canStartRegex = false
				i++
				continue
			}
			if ch == '$' && i+1 < n && src[i+1] == '{' {
				braceDepth++
				templateDepths = append(templateDepths, braceDepth)
				inTemplate = false
				canStartRegex = true
				i += 2
				continue
			}
			i++
			continue
		}

		ch := src[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			i++
			continue
		}

		if ch == '/' && i+1 < n && src[i+1] == '/' {
			offsets = append(offsets, i)
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}

		if ch == '/' && i+1 < n && src[i+1] == '*' {
			offsets = append(offsets, i)
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			continue
		}

		if ch == '\'' || ch == '"' {
			quote := ch
			i++
			for i < n {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == quote {
					i++
					break
				}
				i++
			}
			canStartRegex = false
			continue
		}

		if ch == '`' {
			inTemplate = true
			i++
			continue
		}

		if ch == '/' {
			if canStartRegex {
				i++
				inClass := false
				for i < n {
					c := src[i]
					if c == '\\' {
						i += 2
						continue
					}
					if c == '\n' || c == '\r' {
						break
					}
					if c == '[' {
						inClass = true
					} else if c == ']' {
						inClass = false
					} else if c == '/' && !inClass {
						i++
						for i < n && isJSIdentPart(src[i]) {
							i++
						}
						break
					}
					i++
				}
				canStartRegex = false
			} else {
				i++
				canStartRegex = true
			}
			continue
		}

		switch ch {
		case '{':
			braceDepth++
			canStartRegex = true
			i++
		case '}':
			if len(templateDepths) > 0 && braceDepth == templateDepths[len(templateDepths)-1] {
				templateDepths = templateDepths[:len(templateDepths)-1]
				braceDepth--
				inTemplate = true
				i++
				continue
			}
			if braceDepth > 0 {
				braceDepth--
			}
			canStartRegex = true
			i++
		case '(', '[', ',', ';', ':', '?', '=', '!', '&', '|', '^', '~', '*', '%', '<', '>':
			canStartRegex = true
			i++
		case '+', '-':
			if i+1 < n && src[i+1] == ch {
				i += 2
				canStartRegex = false
			} else {
				i++
				canStartRegex = true
			}
		case ')':
			canStartRegex = false
			i++
		case ']':
			canStartRegex = false
			i++
		case '.':
			if i+2 < n && src[i+1] == '.' && src[i+2] == '.' {
				i += 3
				canStartRegex = true
			} else if i+1 < n && src[i+1] >= '0' && src[i+1] <= '9' {
				i = scanJSNumber(src, i)
				canStartRegex = false
			} else {
				i++
				canStartRegex = false
			}
		default:
			if ch >= '0' && ch <= '9' {
				i = scanJSNumber(src, i)
				canStartRegex = false
				continue
			}
			if isJSIdentStart(src[i]) || ch >= 0x80 {
				start := i
				for i < n {
					if src[i] < 0x80 {
						if !isJSIdentPart(src[i]) {
							break
						}
						i++
					} else {
						_, w := utf8.DecodeRuneInString(src[i:])
						i += w
					}
				}
				word := src[start:i]
				canStartRegex = isRegexPrecedingKeyword(word)
				continue
			}
			i++
		}
	}
	return offsets
}

func isJSIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b == '$'
}

func isJSIdentPart(b byte) bool {
	return isJSIdentStart(b) || (b >= '0' && b <= '9')
}

func isRegexPrecedingKeyword(word string) bool {
	switch word {
	case "return", "throw", "case", "delete", "void", "typeof",
		"await", "yield", "in", "instanceof", "new", "of",
		"else", "do", "export", "default":
		return true
	}
	return false
}

func scanJSNumber(src string, i int) int {
	n := len(src)
	for i < n {
		c := src[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '.' {
			if (c == 'e' || c == 'E') && i+1 < n && (src[i+1] == '+' || src[i+1] == '-') {
				i += 2
				continue
			}
			i++
			continue
		}
		break
	}
	return i
}

var (
	goLineCommentBytes  = []byte("//")
	goBlockCommentBytes = []byte("/*")
)

func TestNoCodeComments(t *testing.T) {
	t.Parallel()
	var goPaths []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && shouldSkipCommentWalkDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		goPaths = append(goPaths, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	ch := make(chan string, len(goPaths))
	for _, p := range goPaths {
		ch <- p
	}
	close(ch)
	var (
		mu         sync.Mutex
		violations []string
		scanErr    error
		wg         sync.WaitGroup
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
				if !bytes.Contains(raw, goLineCommentBytes) && !bytes.Contains(raw, goBlockCommentBytes) {
					continue
				}
				f, perr := parser.ParseFile(fset, path, raw, parser.ParseComments)
				if perr != nil {
					mu.Lock()
					if scanErr == nil {
						scanErr = perr
					}
					mu.Unlock()
					return
				}
				var local []string
				for _, cg := range f.Comments {
					for _, c := range cg.List {
						if isAllowedGoDirectiveComment(c.Text) {
							continue
						}
						pos := fset.Position(c.Pos())
						snippet := strings.SplitN(c.Text, "\n", 2)[0]
						local = append(local, fmt.Sprintf("%s:%d:%d: %s", filepath.ToSlash(path), pos.Line, pos.Column, snippet))
					}
				}
				if len(local) > 0 {
					mu.Lock()
					violations = append(violations, local...)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	if scanErr != nil {
		t.Fatal(scanErr)
	}

	jsRoots := []string{
		"extension/src",
		"extension/scripts",
		"extension/tests",
		"scripts",
		".github/ui-preview",
	}
	for _, root := range jsRoots {
		err := filepath.WalkDir(filepath.FromSlash(root), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if shouldSkipCommentWalkDir(path, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".js") && !strings.HasSuffix(path, ".mjs") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !bytes.Contains(raw, goLineCommentBytes) && !bytes.Contains(raw, goBlockCommentBytes) {
				return nil
			}
			src := string(raw)
			for _, off := range scanJSComments(src) {
				line, col := offsetToLineCol(src, off)
				end := off + 48
				if end > len(src) {
					end = len(src)
				}
				snippet := strings.SplitN(src[off:end], "\n", 2)[0]
				violations = append(violations, fmt.Sprintf("%s:%d:%d: %s", filepath.ToSlash(path), line, col, snippet))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	slices.Sort(violations)
	if len(violations) > 0 {
		limit := len(violations)
		if limit > 30 {
			limit = 30
		}
		t.Errorf("found %d non-directive code comments (showing first %d):\n%s",
			len(violations), limit, strings.Join(violations[:limit], "\n"))
	}
}

func TestScanJSCommentsUnit(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []int
	}{
		{
			name: "line comment",
			src:  "// foo\nconst a = 1;",
			want: []int{0},
		},
		{
			name: "block comment",
			src:  "const a = 1; /* bar */ const b = 2;",
			want: []int{13},
		},
		{
			name: "trailing line comment",
			src:  "const x = 1; // trail",
			want: []int{13},
		},
		{
			name: "double quoted url string",
			src:  `const u = "https://example.com";`,
			want: nil,
		},
		{
			name: "single quoted block comment text",
			src:  `const s = '/* keep */';`,
			want: nil,
		},
		{
			name: "template literal comment-like text",
			src:  "const t = `// ${a} /* keep */`;",
			want: nil,
		},
		{
			name: "shebang on first line",
			src:  "#!/usr/bin/env node\nconst x = 1;",
			want: nil,
		},
		{
			name: "regex literal with escaped slashes",
			src:  `const re = /https?:\/\/foo/g;`,
			want: nil,
		},
		{
			name: "nested template expression with object and comment",
			src:  "const s = `a ${ { k: 1 } } /* keep */`; // real",
			want: []int{40},
		},
		{
			name: "division not regex",
			src:  "const r = a / b; // after div",
			want: []int{17},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := scanJSComments(tc.src)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("scanJSComments(%q) = %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}
