package xpi

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

const schemePrefix = "gotero-xpi://"

type manifestZoteroTarget struct {
	ID               string `json:"id"`
	Version          string `json:"version"`
	StrictMinVersion string `json:"strict_min_version"`
	StrictMaxVersion string `json:"strict_max_version"`
}

type manifestFile struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Author      string `json:"author"`
	HomepageURL string `json:"homepage_url"`
	Developer   struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"developer"`
	Applications struct {
		Zotero manifestZoteroTarget `json:"zotero"`
	} `json:"applications"`
	BrowserSpecificSettings struct {
		Zotero manifestZoteroTarget `json:"zotero"`
	} `json:"browser_specific_settings"`
}

func (m manifestFile) zoteroTarget() manifestZoteroTarget {
	if m.Applications.Zotero.ID != "" {
		return m.Applications.Zotero
	}
	return m.BrowserSpecificSettings.Zotero
}

func CompareVersion(a, b string) int {
	pa := splitVersionParts(a)
	pb := splitVersionParts(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		sa := "0"
		if i < len(pa) {
			sa = pa[i]
		}
		sb := "0"
		if i < len(pb) {
			sb = pb[i]
		}
		if sa == sb {
			continue
		}
		if sa == "*" {
			return 1
		}
		if sb == "*" {
			return -1
		}
		na, erra := strconv.Atoi(sa)
		nb, errb := strconv.Atoi(sb)
		if erra == nil && errb == nil {
			if na < nb {
				return -1
			}
			if na > nb {
				return 1
			}
			continue
		}
		if sa < sb {
			return -1
		}
		return 1
	}
	return 0
}

func splitVersionParts(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	return strings.Split(v, ".")
}

func IsVersionCompatible(minVer, maxVer, currentVer string) bool {
	if minVer = strings.TrimSpace(minVer); minVer != "" {
		if CompareVersion(currentVer, minVer) < 0 {
			return false
		}
	}
	if maxVer = strings.TrimSpace(maxVer); maxVer != "" {
		if CompareVersion(currentVer, maxVer) > 0 {
			return false
		}
	}
	return true
}

type archive struct {
	path     string
	index    map[string]int
	chromeMu sync.RWMutex
	chrome   map[string]string
}

func openArchive(p string) (*archive, error) {
	zr, err := zip.OpenReader(p)
	if err != nil {
		return nil, fmt.Errorf("xpi: 打开 %s 失败：%w", p, err)
	}
	defer zr.Close()
	a := &archive{path: p, index: map[string]int{}}
	for i, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		a.index[cleanEntry(f.Name)] = i
	}
	return a, nil
}

func (a *archive) names() []string {
	out := make([]string, 0, len(a.index))
	for name := range a.index {
		out = append(out, name)
	}
	return out
}

func (a *archive) has(name string) bool {
	_, ok := a.index[name]
	return ok
}

func (a *archive) entry(name string) ([]byte, bool) {
	i, ok := a.index[name]
	if !ok {
		return nil, false
	}
	zr, err := zip.OpenReader(a.path)
	if err != nil {
		return nil, false
	}
	defer zr.Close()
	if i >= len(zr.File) || cleanEntry(zr.File[i].Name) != name {
		i = -1
		for j, f := range zr.File {
			if cleanEntry(f.Name) == name {
				i = j
				break
			}
		}
		if i < 0 {
			return nil, false
		}
	}
	rc, err := zr.File[i].Open()
	if err != nil {
		return nil, false
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		return nil, false
	}
	return b, true
}

func cleanEntry(name string) string {
	name = strings.TrimPrefix(name, "./")
	return path.Clean("/" + name)[1:]
}

func archivePath(ref string) (string, bool) {
	u := strings.TrimSpace(ref)
	if i := strings.Index(u, "://"); i >= 0 {
		rest := u[i+3:]
		j := strings.Index(rest, "/")
		if j < 0 {
			return "", false
		}
		u = rest[j+1:]
	}
	return u, true
}

func (a *archive) registerChrome(kind, pkg, base string) {
	dir, ok := archivePath(base)
	if !ok {
		return
	}
	dir = strings.TrimPrefix(dir, "/")
	if dir != "" && !strings.HasSuffix(dir, "/") {
		dir += "/"
	}
	a.chromeMu.Lock()
	defer a.chromeMu.Unlock()
	if a.chrome == nil {
		a.chrome = map[string]string{}
	}
	a.chrome[pkg+"/"+kind] = dir
}

func (a *archive) chromeEntry(ref string) (string, bool) {
	const prefix = "chrome://"
	u := strings.TrimSpace(ref)
	if !strings.HasPrefix(u, prefix) {
		return "", false
	}
	parts := strings.SplitN(u[len(prefix):], "/", 3)
	if len(parts) < 3 {
		return "", false
	}
	a.chromeMu.RLock()
	dir, ok := a.chrome[parts[0]+"/"+parts[1]]
	a.chromeMu.RUnlock()
	if !ok {
		return "", false
	}
	return dir + parts[2], true
}

func (a *archive) resolve(ref string) (string, bool) {
	u, ok := a.chromeEntry(ref)
	if !ok {
		if u, ok = archivePath(ref); !ok {
			return "", false
		}
	}
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	name := path.Clean("/" + u)[1:]
	src, ok := a.entry(name)
	if !ok {
		return "", false
	}
	return string(src), true
}

func (a *archive) read(ref string) (string, error) {
	src, ok := a.resolve(ref)
	if !ok {
		return "", fmt.Errorf("xpi: 找不到文件 %s", ref)
	}
	return src, nil
}

type prefs struct {
	path   string
	values map[string]any
}

func newPrefs(a *archive, prefsPath string) *prefs {
	p := &prefs{path: prefsPath, values: map[string]any{}}
	if src, ok := a.resolve("prefs.js"); ok {
		for k, v := range parsePrefs(src) {
			p.values[k] = v
		}
	}
	if prefsPath != "" {
		if b, err := os.ReadFile(prefsPath); err == nil {
			user := map[string]any{}
			if json.Unmarshal(b, &user) == nil {
				for k, v := range user {
					p.values[k] = v
				}
			}
		}
	}
	return p
}

func (p *prefs) get(key string) (any, bool) {
	v, ok := p.values[key]
	return v, ok
}

func (p *prefs) set(key string, value any) error {
	p.values[key] = value
	return p.save()
}

func (p *prefs) clear(key string) error {
	delete(p.values, key)
	return p.save()
}

func (p *prefs) save() error {
	if p.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(p.values, "", "  ")
	if err != nil {
		return err
	}
	if dir := filepath.Dir(p.path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(p.path, append(b, '\n'), 0o644)
}

func parsePrefs(src string) map[string]any {
	out := map[string]any{}
	for {
		i := strings.Index(src, "pref(")
		if i < 0 {
			return out
		}
		rest := src[i+len("pref("):]
		key, after, ok := scanString(rest)
		if !ok {
			src = rest
			continue
		}
		after = strings.TrimLeft(after, " \t\r\n")
		if !strings.HasPrefix(after, ",") {
			src = after
			continue
		}
		after = strings.TrimLeft(after[1:], " \t\r\n")
		var value any
		switch {
		case strings.HasPrefix(after, jsonStringifyCall):
			inner, next, ok := scanJSONStringify(after)
			if !ok {
				src = after
				continue
			}
			s, err := evalJSString(inner)
			if err != nil {
				src = next
				continue
			}
			value = s
			after = next
		case strings.HasPrefix(after, "true"):
			value = true
			after = after[len("true"):]
		case strings.HasPrefix(after, "false"):
			value = false
			after = after[len("false"):]
		case strings.HasPrefix(after, "\"") || strings.HasPrefix(after, "'"):
			v, next, ok := scanString(after)
			if !ok {
				src = after
				continue
			}
			value = v
			after = next
		default:
			end := strings.IndexAny(after, "),")
			if end < 0 {
				return out
			}
			num, err := strconv.ParseFloat(strings.TrimSpace(after[:end]), 64)
			if err != nil {
				src = after
				continue
			}
			value = num
			after = after[end:]
		}
		out[key] = value
		src = after
	}
}

func scanString(s string) (string, string, bool) {
	if len(s) < 2 {
		return "", s, false
	}
	quote := s[0]
	if quote != '"' && quote != '\'' && quote != '`' {
		return "", s, false
	}
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == quote {
			return b.String(), s[i+1:], true
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			return "", s, false
		}
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if i+4 >= len(s) {
				return "", s, false
			}
			n, err := strconv.ParseUint(s[i+1:i+5], 16, 32)
			if err != nil {
				return "", s, false
			}
			b.WriteRune(rune(n))
			i += 4
		default:
			b.WriteByte(s[i])
		}
	}
	return "", s, false
}

const jsonStringifyCall = "JSON.stringify("

var prefsEvalTimeout = 200 * time.Millisecond

func scanJSONStringify(s string) (string, string, bool) {
	if !strings.HasPrefix(s, jsonStringifyCall) {
		return "", s, false
	}
	start := len(jsonStringifyCall)
	depth := 1
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '"', '\'', '`':
			end, ok := skipJSString(s, i)
			if !ok {
				return "", s, false
			}
			i = end
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return s[start:i], s[i+1:], true
			}
		}
	}
	return "", s, false
}

func skipJSString(s string, at int) (int, bool) {
	quote := s[at]
	for i := at + 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case quote:
			return i, true
		}
	}
	return len(s), false
}

func evalJSString(expr string) (string, error) {
	rt := goja.New()
	timer := time.AfterFunc(prefsEvalTimeout, func() {
		rt.Interrupt(errors.New("xpi: prefs 求值超时"))
	})
	defer timer.Stop()
	v, err := rt.RunString("JSON.stringify(" + expr + ")")
	if err != nil {
		return "", err
	}
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return "", errors.New("xpi: prefs 求值结果为空")
	}
	return v.String(), nil
}
