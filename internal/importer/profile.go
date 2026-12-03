package importer

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"gotero/internal/reader"
	"gotero/internal/store"
)

// RelayedPref describes one Gotero native preference mapped from a Zotero Profile's prefs.js.
type RelayedPref struct {
	SourceKey string
	TargetKey string
	Value     string
	Label     string
	Secret    bool
}

// ProfileExtension describes one .xpi plugin discovered in a Zotero Profile's extensions/ directory.
type ProfileExtension struct {
	ID            string
	Name          string
	Version       string
	FilePath      string
	Builtin       bool
	BuiltinReason string
	PrefCount     int
	Prefs         map[string]any
}

// ProfileSummary is a read-only preview of relayable settings and plugins in a Zotero Profile.
type ProfileSummary struct {
	ProfileDir      string
	PrefsPath       string
	MappedPrefs     []RelayedPref
	PluginPrefCount int
	Extensions      []ProfileExtension
}

// HasRelayData reports whether the profile has any relayable preferences or plugins.
func (s ProfileSummary) HasRelayData() bool {
	return len(s.MappedPrefs) > 0 || len(s.RelayableExtensions()) > 0
}

// RelayableExtensions returns plugins that are not natively built into Gotero and can be copied as .xpi.
func (s ProfileSummary) RelayableExtensions() []ProfileExtension {
	var out []ProfileExtension
	for _, ext := range s.Extensions {
		if !ext.Builtin {
			out = append(out, ext)
		}
	}
	return out
}

// BuiltinExtensions returns plugins whose capabilities are already natively built into Gotero.
func (s ProfileSummary) BuiltinExtensions() []ProfileExtension {
	var out []ProfileExtension
	for _, ext := range s.Extensions {
		if ext.Builtin {
			out = append(out, ext)
		}
	}
	return out
}

// RelayOptions controls which parts of a ProfileSummary are applied during migration.
type RelayOptions struct {
	ExtensionIDs   []string // nil means all non-builtin extensions; non-nil restricts to listed IDs
	SkipRelayPrefs bool
	SkipRelayXPIs  bool
}

// RelayReport summarizes what was actually written by RelayProfileInto.
type RelayReport struct {
	Prefs       int
	PluginPrefs int
	Extensions  int
}

// DetectZoteroProfiles returns detected Zotero profile directories on the current machine,
// ordered from most recently modified to oldest. Strictly read-only.
func DetectZoteroProfiles() []string {
	home, err := userHomeDir()
	if err != nil {
		home = ""
	}
	env := ZoteroEnv{
		Home:         home,
		AppData:      os.Getenv("APPDATA"),
		LocalAppData: os.Getenv("LOCALAPPDATA"),
	}
	return DetectZoteroProfilesFor(runtime.GOOS, env)
}

// DetectZoteroProfilesFor returns detected Zotero profile directories for a given OS and environment.
func DetectZoteroProfilesFor(goos string, env ZoteroEnv) []string {
	seen := map[string]bool{}
	type cand struct {
		dir string
		mod time.Time
	}
	var cands []cand
	add := func(dir string) {
		if strings.TrimSpace(dir) == "" {
			return
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return
		}
		abs = filepath.Clean(abs)
		if seen[abs] {
			return
		}
		var mod time.Time
		if info, err := os.Stat(filepath.Join(abs, "prefs.js")); err == nil && !info.IsDir() {
			mod = info.ModTime()
		} else if info, err := os.Stat(filepath.Join(abs, "extensions")); err == nil && info.IsDir() {
			mod = info.ModTime()
		} else {
			return
		}
		seen[abs] = true
		cands = append(cands, cand{dir: abs, mod: mod})
	}

	for _, root := range zoteroProfileRoots(goos, env) {
		if entries, err := os.ReadDir(root); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					add(filepath.Join(root, e.Name()))
				}
			}
		}
		for _, p := range profileDirsFromINI(root) {
			add(p)
		}
		if strings.EqualFold(filepath.Base(root), "Profiles") {
			for _, p := range profileDirsFromINI(filepath.Dir(root)) {
				add(p)
			}
		}
	}

	sort.Slice(cands, func(i, j int) bool {
		if !cands[i].mod.Equal(cands[j].mod) {
			return cands[i].mod.After(cands[j].mod)
		}
		return cands[i].dir < cands[j].dir
	})
	out := make([]string, 0, len(cands))
	for _, c := range cands {
		out = append(out, c.dir)
	}
	return out
}

// DetectZoteroProfileForDataDir finds the best-matching Zotero profile for zoteroDataDir.
func DetectZoteroProfileForDataDir(zoteroDataDir string) string {
	return MatchZoteroProfile(zoteroDataDir, DetectZoteroProfiles())
}

// MatchZoteroProfile picks the profile directory matching zoteroDataDir (by prefs.js dataDir),
// falling back to the first (newest) profile in profileDirs.
func MatchZoteroProfile(zoteroDataDir string, profileDirs []string) string {
	if len(profileDirs) == 0 {
		return ""
	}
	want := ""
	if strings.TrimSpace(zoteroDataDir) != "" {
		if abs, err := filepath.Abs(zoteroDataDir); err == nil {
			want = filepath.Clean(abs)
		}
	}
	if want != "" {
		for _, p := range profileDirs {
			if dir, ok := dataDirPref(filepath.Join(p, "prefs.js")); ok {
				if abs, err := filepath.Abs(dir); err == nil && samePath(filepath.Clean(abs), want) {
					return p
				}
			}
		}
	}
	return profileDirs[0]
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// ProbeProfile inspects a Zotero profile directory (prefs.js + extensions/*.xpi) strictly read-only.
func ProbeProfile(profileDir string) (ProfileSummary, error) {
	dir := strings.TrimSpace(profileDir)
	if dir == "" {
		return ProfileSummary{}, fmt.Errorf("importer: Zotero profile 目录为空")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ProfileSummary{}, err
	}
	abs = filepath.Clean(abs)
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return ProfileSummary{}, fmt.Errorf("importer: Zotero profile 目录不存在：%s", abs)
	}

	summary := ProfileSummary{ProfileDir: abs}
	var allPrefs map[string]any
	prefsPath := filepath.Join(abs, "prefs.js")
	if raw, err := os.ReadFile(prefsPath); err == nil {
		summary.PrefsPath = prefsPath
		allPrefs = ParsePrefsJS(string(raw))
		summary.MappedPrefs = extractMappedPrefs(allPrefs)
		summary.PluginPrefCount = countThirdPartyPluginPrefs(allPrefs)
	}

	exts, err := scanProfileExtensions(filepath.Join(abs, "extensions"), allPrefs)
	if err != nil {
		return summary, err
	}
	summary.Extensions = exts
	return summary, nil
}

// RelayProfileInto applies selected Zotero Profile preferences and .xpi plugins into tmpDir
// without overwriting any local Gotero prefs or already-installed .xpi files/keys.
func RelayProfileInto(tmpDir string, summary ProfileSummary, opts RelayOptions) (RelayReport, error) {
	var rep RelayReport

	if !opts.SkipRelayPrefs && len(summary.MappedPrefs) > 0 {
		db, err := store.Open(filepath.Join(tmpDir, "gotero.db"))
		if err != nil {
			return rep, fmt.Errorf("importer: 打开新文库写入接力偏好失败：%w", err)
		}
		var writeErr error
		for _, p := range summary.MappedPrefs {
			if strings.TrimSpace(p.TargetKey) == "" || strings.TrimSpace(p.Value) == "" {
				continue
			}
			// Never overwrite an existing non-empty local Gotero setting.
			if strings.TrimSpace(db.Pref(p.TargetKey, "")) != "" {
				continue
			}
			if err := db.SetPref(p.TargetKey, p.Value); err != nil {
				writeErr = err
				break
			}
			rep.Prefs++
		}
		closeErr := db.Close()
		if writeErr != nil {
			return rep, fmt.Errorf("importer: 写入接力偏好失败：%w", writeErr)
		}
		if closeErr != nil {
			return rep, fmt.Errorf("importer: 关闭新文库失败：%w", closeErr)
		}
	}

	if !opts.SkipRelayXPIs {
		var allow map[string]bool
		if opts.ExtensionIDs != nil {
			allow = make(map[string]bool, len(opts.ExtensionIDs))
			for _, id := range opts.ExtensionIDs {
				allow[id] = true
			}
		}
		extDir := filepath.Join(tmpDir, "extensions")
		for _, ext := range summary.Extensions {
			if ext.Builtin || ext.ID == "" || ext.FilePath == "" {
				continue
			}
			if allow != nil && !allow[ext.ID] {
				continue
			}
			if err := os.MkdirAll(extDir, 0o755); err != nil {
				return rep, fmt.Errorf("importer: 创建扩展目录失败：%w", err)
			}
			dstXPI := filepath.Join(extDir, url.PathEscape(ext.ID)+".xpi")
			if _, err := os.Stat(dstXPI); os.IsNotExist(err) {
				if err := copyFile(ext.FilePath, dstXPI); err != nil {
					return rep, fmt.Errorf("importer: 复制插件 %s 失败：%w", ext.ID, err)
				}
				rep.Extensions++
			}
			if len(ext.Prefs) > 0 {
				added, err := mergePluginPrefsFile(filepath.Join(extDir, "prefs", url.PathEscape(ext.ID)+".json"), ext.Prefs)
				if err != nil {
					return rep, fmt.Errorf("importer: 写入插件 %s 偏好失败：%w", ext.ID, err)
				}
				rep.PluginPrefs += added
			}
		}
	}

	return rep, nil
}

func mergePluginPrefsFile(path string, incoming map[string]any) (int, error) {
	if len(incoming) == 0 {
		return 0, nil
	}
	merged := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &merged)
	}
	added := 0
	for k, v := range incoming {
		if _, exists := merged[k]; exists {
			continue
		}
		merged[k] = v
		added++
	}
	if added == 0 {
		return 0, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	b, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		return 0, err
	}
	return added, nil
}

// ParsePrefsJS parses Mozilla/Zotero prefs.js entries of the form user_pref("key", value); or pref("key", value);.
func ParsePrefsJS(src string) map[string]any {
	out := map[string]any{}
	n := len(src)
	i := 0
	for i < n {
		// Skip whitespace and comments.
		i = skipJSWSAndComments(src, i)
		if i >= n {
			break
		}
		// Look for identifier user_pref or pref.
		if !isJSIdentStart(src[i]) {
			// Skip strings cleanly so user_pref inside strings is not misparsed.
			if src[i] == '"' || src[i] == '\'' {
				_, next, ok := parseJSString(src, i)
				if ok {
					i = next
					continue
				}
			}
			i++
			continue
		}
		start := i
		for i < n && isJSIdentPart(src[i]) {
			i++
		}
		ident := src[start:i]
		if ident != "user_pref" && ident != "pref" {
			continue
		}
		j := skipJSWSAndComments(src, i)
		if j >= n || src[j] != '(' {
			i = j
			continue
		}
		j = skipJSWSAndComments(src, j+1)
		key, next, ok := parseJSString(src, j)
		if !ok {
			i = j
			continue
		}
		j = skipJSWSAndComments(src, next)
		if j >= n || src[j] != ',' {
			i = j
			continue
		}
		j = skipJSWSAndComments(src, j+1)
		val, next, ok := parseJSValue(src, j)
		if !ok {
			i = j
			continue
		}
		j = skipJSWSAndComments(src, next)
		if j < n && src[j] == ')' {
			j++
		}
		if key != "" {
			out[key] = val
		}
		i = j
	}
	return out
}

func skipJSWSAndComments(s string, i int) int {
	n := len(s)
	for i < n {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if c == '/' && i+1 < n {
			if s[i+1] == '/' {
				i += 2
				for i < n && s[i] != '\n' {
					i++
				}
				continue
			}
			if s[i+1] == '*' {
				i += 2
				for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
					i++
				}
				if i+1 < n {
					i += 2
				} else {
					i = n
				}
				continue
			}
		}
		break
	}
	return i
}

func isJSIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
}

func isJSIdentPart(c byte) bool {
	return isJSIdentStart(c) || (c >= '0' && c <= '9')
}

func parseJSString(s string, i int) (string, int, bool) {
	n := len(s)
	if i >= n || (s[i] != '"' && s[i] != '\'') {
		return "", i, false
	}
	quote := s[i]
	i++
	var b strings.Builder
	for i < n {
		c := s[i]
		if c == quote {
			return b.String(), i + 1, true
		}
		if c == '\\' {
			i++
			if i >= n {
				return "", i, false
			}
			esc := s[i]
			switch esc {
			case '\\', '"', '\'', '/':
				b.WriteByte(esc)
				i++
			case 'b':
				b.WriteByte('\b')
				i++
			case 'f':
				b.WriteByte('\f')
				i++
			case 'n':
				b.WriteByte('\n')
				i++
			case 'r':
				b.WriteByte('\r')
				i++
			case 't':
				b.WriteByte('\t')
				i++
			case 'v':
				b.WriteByte('\v')
				i++
			case '0':
				b.WriteByte(0)
				i++
			case '\r':
				i++
				if i < n && s[i] == '\n' {
					i++
				}
			case '\n':
				i++
			case 'x':
				if i+3 <= n {
					if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
						b.WriteRune(rune(v))
						i += 3
						continue
					}
				}
				b.WriteByte('x')
				i++
			case 'u':
				if i+1 < n && s[i+1] == '{' {
					end := strings.IndexByte(s[i+2:], '}')
					if end > 0 {
						if v, err := strconv.ParseUint(s[i+2:i+2+end], 16, 32); err == nil && utf8.ValidRune(rune(v)) {
							b.WriteRune(rune(v))
							i += 2 + end + 1
							continue
						}
					}
				}
				if i+5 <= n {
					if r1, err := strconv.ParseUint(s[i+1:i+5], 16, 16); err == nil {
						i += 5
						u1 := rune(r1)
						if utf16.IsSurrogate(u1) && i+6 <= n && s[i] == '\\' && s[i+1] == 'u' {
							if r2, err2 := strconv.ParseUint(s[i+2:i+6], 16, 16); err2 == nil {
								b.WriteRune(utf16.DecodeRune(u1, rune(r2)))
								i += 6
								continue
							}
						}
						b.WriteRune(u1)
						continue
					}
				}
				b.WriteByte('u')
				i++
			default:
				b.WriteByte(esc)
				i++
			}
			continue
		}
		b.WriteByte(c)
		i++
	}
	return "", i, false
}

func parseJSValue(s string, i int) (any, int, bool) {
	n := len(s)
	if i >= n {
		return nil, i, false
	}
	switch s[i] {
	case '"', '\'':
		return parseJSString(s, i)
	case 't':
		if strings.HasPrefix(s[i:], "true") && (i+4 == n || !isJSIdentPart(s[i+4])) {
			return true, i + 4, true
		}
	case 'f':
		if strings.HasPrefix(s[i:], "false") && (i+5 == n || !isJSIdentPart(s[i+5])) {
			return false, i + 5, true
		}
	case 'n':
		if strings.HasPrefix(s[i:], "null") && (i+4 == n || !isJSIdentPart(s[i+4])) {
			return nil, i + 4, true
		}
	default:
		if s[i] == '-' || s[i] == '+' || (s[i] >= '0' && s[i] <= '9') {
			start := i
			if s[i] == '-' || s[i] == '+' {
				i++
			}
			isFloat := false
			for i < n && s[i] >= '0' && s[i] <= '9' {
				i++
			}
			if i < n && s[i] == '.' {
				isFloat = true
				i++
				for i < n && s[i] >= '0' && s[i] <= '9' {
					i++
				}
			}
			if i < n && (s[i] == 'e' || s[i] == 'E') {
				isFloat = true
				i++
				if i < n && (s[i] == '+' || s[i] == '-') {
					i++
				}
				for i < n && s[i] >= '0' && s[i] <= '9' {
					i++
				}
			}
			raw := s[start:i]
			if !isFloat {
				if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
					return v, i, true
				}
			}
			if v, err := strconv.ParseFloat(raw, 64); err == nil {
				return v, i, true
			}
		}
	}
	return nil, i, false
}

func prefStringVal(m map[string]any, key string) (string, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	s = strings.TrimSpace(s)
	return s, s != ""
}

func prefBoolVal(m map[string]any, key string) (bool, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return false, false
	}
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1":
			return true, true
		case "false", "0":
			return false, true
		}
	case int64:
		return x != 0, true
	case float64:
		return x != 0, true
	}
	return false, false
}

func extractMappedPrefs(all map[string]any) []RelayedPref {
	if len(all) == 0 {
		return nil
	}
	byTarget := map[string]RelayedPref{}
	put := func(p RelayedPref) {
		if strings.TrimSpace(p.TargetKey) == "" || strings.TrimSpace(p.Value) == "" {
			return
		}
		if _, exists := byTarget[p.TargetKey]; !exists {
			byTarget[p.TargetKey] = p
		}
	}

	extractTranslatePrefs(all, put)
	extractEasyScholarPrefs(all, put)
	extractRenamePrefs(all, put)
	extractEtherealStylePrefs(all, put)

	out := make([]RelayedPref, 0, len(byTarget))
	for _, p := range byTarget {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TargetKey < out[j].TargetKey })
	return out
}

func extractTranslatePrefs(all map[string]any, put func(RelayedPref)) {
	const prefix = "extensions.zotero.ZoteroPDFTranslate."

	srcSvc := ""
	if rawSvc, ok := prefStringVal(all, prefix+"translateSource"); ok {
		if mapped, label := mapTranslateService(rawSvc); mapped != "" {
			srcSvc = mapped
			put(RelayedPref{
				SourceKey: prefix + "translateSource",
				TargetKey: "langtr.service",
				Value:     mapped,
				Label:     "默认翻译服务：" + label,
			})
		}
	}

	if lang, ok := prefStringVal(all, prefix+"targetLanguage"); ok {
		if norm := normalizeTargetLang(lang); norm != "" {
			put(RelayedPref{
				SourceKey: prefix + "targetLanguage",
				TargetKey: "langtr.to",
				Value:     norm,
				Label:     "翻译目标语言：" + norm,
			})
		}
	}

	if auto, ok := prefBoolVal(all, prefix+"enableAuto"); ok {
		val := "false"
		if auto {
			val = "true"
		}
		put(RelayedPref{
			SourceKey: prefix + "enableAuto",
			TargetKey: "langtr.autoSelect",
			Value:     val,
			Label:     "划词自动翻译设置",
		})
	}

	// 1. Parse aggregate secret JSON / string keys (secret, secrets, apiKey, apikey, api_key).
	for _, suffix := range []string{"secret", "secrets", "apiKey", "apikey", "api_key"} {
		key := prefix + suffix
		raw, ok := prefStringVal(all, key)
		if !ok {
			continue
		}
		var obj map[string]any
		if strings.HasPrefix(raw, "{") && json.Unmarshal([]byte(raw), &obj) == nil {
			keys := make([]string, 0, len(obj))
			for k := range obj {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, svc := range keys {
				valStr := anyToTrimmedString(obj[svc])
				if valStr == "" {
					continue
				}
				applyTranslateSecret(key, svc, valStr, put)
			}
		} else if srcSvc != "" {
			applyTranslateSecret(key, srcSvc, raw, put)
		}
	}

	// 2. Parse per-service secret / endpoint / model keys.
	svcAliases := []string{"deepl", "deeplfree", "deeplx", "baidu", "tencent", "youdao", "caiyun", "niutrans", "openai", "gpt", "chatgpt", "deepseek"}
	for _, svc := range svcAliases {
		for _, field := range []string{"secret", "apiKey", "apikey", "api_key", "token", "key"} {
			k := prefix + svc + "." + field
			if v, ok := prefStringVal(all, k); ok {
				applyTranslateSecret(k, svc, v, put)
			}
		}
	}
	for _, svc := range []string{"openai", "gpt", "chatgpt", "deepseek"} {
		for _, field := range []string{"endpoint", "baseURL", "baseurl", "api"} {
			k := prefix + svc + "." + field
			if v, ok := prefStringVal(all, k); ok {
				put(RelayedPref{
					SourceKey: k,
					TargetKey: "langtr.key.openai.baseurl",
					Value:     v,
					Label:     "OpenAI 兼容翻译接口地址",
				})
			}
		}
		k := prefix + svc + ".model"
		if v, ok := prefStringVal(all, k); ok {
			put(RelayedPref{
				SourceKey: k,
				TargetKey: "langtr.key.openai.model",
				Value:     v,
				Label:     "OpenAI 兼容翻译模型",
			})
		}
	}
}

func applyTranslateSecret(sourceKey, svc, raw string, put func(RelayedPref)) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	switch strings.ToLower(strings.TrimSpace(svc)) {
	case "deepl", "deeplfree", "deeplx":
		put(RelayedPref{
			SourceKey: sourceKey,
			TargetKey: "langtr.key.deepl.key",
			Value:     raw,
			Label:     "DeepL 翻译密钥",
			Secret:    true,
		})
	case "baidu":
		if appID, key, ok := splitPairSecret(raw); ok {
			put(RelayedPref{SourceKey: sourceKey, TargetKey: "langtr.key.baidu.appid", Value: appID, Label: "百度翻译 AppID", Secret: true})
			put(RelayedPref{SourceKey: sourceKey, TargetKey: "langtr.key.baidu.key", Value: key, Label: "百度翻译密钥", Secret: true})
		}
	case "tencent":
		if sid, skey, ok := splitPairSecret(raw); ok {
			put(RelayedPref{SourceKey: sourceKey, TargetKey: "langtr.key.tencent.secretid", Value: sid, Label: "腾讯翻译君 SecretId", Secret: true})
			put(RelayedPref{SourceKey: sourceKey, TargetKey: "langtr.key.tencent.secretkey", Value: skey, Label: "腾讯翻译君 SecretKey", Secret: true})
		}
	case "youdao":
		if appID, key, ok := splitPairSecret(raw); ok {
			put(RelayedPref{SourceKey: sourceKey, TargetKey: "langtr.key.youdao.appid", Value: appID, Label: "有道智云应用 ID", Secret: true})
			put(RelayedPref{SourceKey: sourceKey, TargetKey: "langtr.key.youdao.key", Value: key, Label: "有道智云密钥", Secret: true})
		}
	case "caiyun":
		put(RelayedPref{
			SourceKey: sourceKey,
			TargetKey: "langtr.key.caiyun.token",
			Value:     raw,
			Label:     "彩云小译令牌",
			Secret:    true,
		})
	case "niutrans":
		put(RelayedPref{
			SourceKey: sourceKey,
			TargetKey: "langtr.key.niutrans.key",
			Value:     raw,
			Label:     "小牛翻译密钥",
			Secret:    true,
		})
	case "openai", "gpt", "chatgpt", "deepseek":
		put(RelayedPref{
			SourceKey: sourceKey,
			TargetKey: "langtr.key.openai.key",
			Value:     raw,
			Label:     "OpenAI 兼容翻译密钥",
			Secret:    true,
		})
	}
}

func splitPairSecret(raw string) (string, string, bool) {
	if a, b, ok := strings.Cut(raw, "#"); ok {
		a, b = strings.TrimSpace(a), strings.TrimSpace(b)
		if a != "" && b != "" {
			return a, b, true
		}
	}
	if a, b, ok := strings.Cut(raw, ":"); ok {
		a, b = strings.TrimSpace(a), strings.TrimSpace(b)
		if a != "" && b != "" {
			return a, b, true
		}
	}
	return "", "", false
}

func anyToTrimmedString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	default:
		return ""
	}
}

func mapTranslateService(raw string) (provider, label string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "google", "googleapi":
		return "google", "谷歌翻译"
	case "edge", "bing", "microsoft", "msedge":
		return "edge", "微软翻译"
	case "deepl", "deeplfree", "deeplx":
		return "deepl", "DeepL"
	case "baidu":
		return "baidu", "百度翻译"
	case "tencent":
		return "tencent", "腾讯翻译君"
	case "youdao":
		return "youdao", "有道智云"
	case "caiyun":
		return "caiyun", "彩云小译"
	case "niutrans":
		return "niutrans", "小牛翻译"
	case "openai", "gpt", "chatgpt", "deepseek":
		return "openai", "OpenAI 兼容接口"
	}
	return "", ""
}

func normalizeTargetLang(raw string) string {
	s := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "_", "-")))
	switch s {
	case "zh", "zh-cn", "zh-hans", "zh-sg":
		return "zh-CN"
	case "zh-tw", "zh-hk", "zh-hant":
		return "zh-TW"
	case "en", "en-us", "en-gb":
		return "en"
	case "ja", "ja-jp":
		return "ja"
	case "ko", "ko-kr":
		return "ko"
	case "fr", "fr-fr":
		return "fr"
	case "de", "de-de":
		return "de"
	case "es", "es-es":
		return "es"
	case "ru", "ru-ru":
		return "ru"
	case "pt", "pt-br", "pt-pt":
		return "pt"
	case "it", "it-it":
		return "it"
	}
	return ""
}

func extractEasyScholarPrefs(all map[string]any, put func(RelayedPref)) {
	explicit := []string{
		"extensions.zotero.easyscholar.secretKey",
		"extensions.zotero.easyscholar.key",
		"extensions.zotero.easyScholar.secretKey",
		"extensions.zotero.easyScholar.key",
		"extensions.zotero.greener.easyscholar.secretKey",
		"extensions.zotero.greener.easyscholarKey",
		"extensions.zotero.greener.secretKey",
		"extensions.zotero.greenfrog.easyscholar.secretKey",
		"extensions.zotero.greenfrog.easyscholarKey",
		"extensions.zotero.greenfrog.secretKey",
		"extensions.zotero.zoterostyle.easyscholar.secretKey",
		"extensions.zotero.zotero-style.easyscholarKey",
		"extensions.zotero.ethereal-style.easyscholarKey",
	}
	for _, k := range explicit {
		if v, ok := prefStringVal(all, k); ok {
			put(RelayedPref{
				SourceKey: k,
				TargetKey: "jrank.easyscholarKey",
				Value:     v,
				Label:     "期刊分区（easyScholar）密钥",
				Secret:    true,
			})
			return
		}
	}

	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		lk := strings.ToLower(k)
		if !strings.HasPrefix(lk, "extensions.zotero.") {
			continue
		}
		if !strings.Contains(lk, "easyscholar") {
			continue
		}
		if !strings.Contains(lk, "key") && !strings.Contains(lk, "secret") && !strings.Contains(lk, "token") {
			continue
		}
		if v, ok := prefStringVal(all, k); ok {
			put(RelayedPref{
				SourceKey: k,
				TargetKey: "jrank.easyscholarKey",
				Value:     v,
				Label:     "期刊分区（easyScholar）密钥",
				Secret:    true,
			})
			return
		}
	}
}

func extractRenamePrefs(all map[string]any, put func(RelayedPref)) {
	if tmpl, ok := prefStringVal(all, "extensions.zotero.attachmentRenameFormatString"); ok {
		put(RelayedPref{
			SourceKey: "extensions.zotero.attachmentRenameFormatString",
			TargetKey: "attachmentRenameTemplate",
			Value:     tmpl,
			Label:     "附件重命名模板",
		})
	}
	if v, ok := prefBoolVal(all, "extensions.zotero.autoRenameFiles"); ok {
		put(RelayedPref{
			SourceKey: "extensions.zotero.autoRenameFiles",
			TargetKey: "autoRenameFiles",
			Value:     strconv.FormatBool(v),
			Label:     "自动重命名附件",
		})
	}
	if v, ok := prefBoolVal(all, "extensions.zotero.autoRenameFiles.linked"); ok {
		put(RelayedPref{
			SourceKey: "extensions.zotero.autoRenameFiles.linked",
			TargetKey: "autoRenameFiles.linked",
			Value:     strconv.FormatBool(v),
			Label:     "自动重命名链接附件",
		})
	}
	if v, ok := prefBoolVal(all, "extensions.zotero.autoRecognizeFiles"); ok {
		put(RelayedPref{
			SourceKey: "extensions.zotero.autoRecognizeFiles",
			TargetKey: "autoRecognizeFiles",
			Value:     strconv.FormatBool(v),
			Label:     "自动识别附件元数据",
		})
	}
}

func extractEtherealStylePrefs(all map[string]any, put func(RelayedPref)) {
	const prefix = "extensions.zotero.zoterostyle."

	if rawColor, ok := prefStringVal(all, prefix+"titleColumn.color"); ok {
		if hex, ok := reader.ParseAnnotColorHex(rawColor); ok {
			put(RelayedPref{
				SourceKey: prefix + "titleColumn.color",
				TargetKey: "reader.readTimeHeatColor",
				Value:     hex,
				Label:     "阅读热力图颜色",
			})
		}
	}

	if rawOp, ok := prefStringVal(all, prefix+"titleColumn.opacity"); ok {
		if f, err := strconv.ParseFloat(strings.TrimSpace(rawOp), 64); err == nil && f >= 0.05 && f <= 1.0 {
			put(RelayedPref{
				SourceKey: prefix + "titleColumn.opacity",
				TargetKey: "reader.readTimeHeatOpacity",
				Value:     strconv.FormatFloat(f, 'f', 2, 64),
				Label:     "阅读热力图透明度",
			})
		}
	}

	if v, ok := prefBoolVal(all, prefix+"readingProgress.recordingEnabled"); ok {
		put(RelayedPref{
			SourceKey: prefix + "readingProgress.recordingEnabled",
			TargetKey: "reader.readTimeHeat",
			Value:     strconv.FormatBool(v),
			Label:     "记录阅读时长与热力图",
		})
	}

	if rawColors, ok := prefStringVal(all, prefix+"annotationColors"); ok {
		if encoded, ok := convertEtherealAnnotColors(rawColors); ok {
			put(RelayedPref{
				SourceKey: prefix + "annotationColors",
				TargetKey: "reader.annotationColors",
				Value:     encoded,
				Label:     "批注自定义颜色（Ethereal Style）",
			})
		}
	}

	if rawViews, ok := prefStringVal(all, prefix+"viewGroups"); ok {
		if encoded, ok := convertEtherealViewGroups(rawViews); ok {
			put(RelayedPref{
				SourceKey: prefix + "viewGroups",
				TargetKey: "table.viewGroups",
				Value:     encoded,
				Label:     "多视图列组（Ethereal Style）",
			})
		}
	}
}

func convertEtherealAnnotColors(raw string) (string, bool) {
	var pairs [][]string
	if err := json.Unmarshal([]byte(raw), &pairs); err != nil || len(pairs) == 0 {
		return "", false
	}
	list := make([]reader.AnnotColor, 0, len(pairs))
	seen := map[string]bool{}
	for _, p := range pairs {
		if len(p) < 2 {
			continue
		}
		name, val := strings.TrimSpace(p[0]), strings.TrimSpace(p[1])
		hex, ok := reader.ParseAnnotColorHex(val)
		if !ok || seen[hex] {
			continue
		}
		seen[hex] = true
		if len([]rune(name)) > reader.AnnotColorNameMax {
			name = string([]rune(name)[:reader.AnnotColorNameMax])
		}
		list = append(list, reader.AnnotColor{Name: name, Value: hex})
		if len(list) >= reader.AnnotColorMax {
			break
		}
	}
	if len(list) == 0 {
		return "", false
	}
	encoded, err := reader.EncodeAnnotColors(list)
	if err != nil {
		return "", false
	}
	return encoded, true
}

func convertEtherealViewGroups(raw string) (string, bool) {
	type esColPref struct {
		DataKey string  `json:"dataKey"`
		Ordinal int     `json:"ordinal"`
		Hidden  bool    `json:"hidden"`
		Width   float32 `json:"width"`
	}
	type esViewGroup struct {
		Name     string               `json:"name"`
		DataKeys []string             `json:"dataKeys"`
		Prefs    map[string]esColPref `json:"prefs"`
	}
	type goteroView struct {
		Name    string             `json:"name"`
		Columns []string           `json:"columns,omitempty"`
		Order   []string           `json:"order,omitempty"`
		Widths  map[string]float32 `json:"widths,omitempty"`
	}
	type goteroViewsSaved struct {
		Views   []goteroView `json:"views,omitempty"`
		Current string       `json:"current,omitempty"`
	}

	var src []esViewGroup
	if err := json.Unmarshal([]byte(raw), &src); err != nil || len(src) == 0 {
		return "", false
	}
	var out []goteroView
	for _, g := range src {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			continue
		}
		seen := map[string]bool{}
		var cols []string
		widths := map[string]float32{}
		addCol := func(zKey string) {
			gid := mapEtherealColumnKey(zKey)
			if gid == "" || seen[gid] {
				return
			}
			seen[gid] = true
			cols = append(cols, gid)
			if p, ok := g.Prefs[zKey]; ok && p.Width >= 32 && p.Width <= 1200 {
				widths[gid] = p.Width
			}
		}
		for _, k := range g.DataKeys {
			addCol(k)
		}
		if len(cols) == 0 && len(g.Prefs) > 0 {
			type kv struct {
				k string
				o int
			}
			var list []kv
			for k, p := range g.Prefs {
				if !p.Hidden {
					list = append(list, kv{k: k, o: p.Ordinal})
				}
			}
			sort.Slice(list, func(i, j int) bool { return list[i].o < list[j].o })
			for _, x := range list {
				addCol(x.k)
			}
		}
		if !seen["title"] {
			cols = append([]string{"title"}, cols...)
		}
		if len(cols) == 0 {
			continue
		}
		v := goteroView{Name: name, Columns: cols, Order: cols}
		if len(widths) > 0 {
			v.Widths = widths
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return "", false
	}
	b, err := json.Marshal(goteroViewsSaved{Views: out})
	if err != nil {
		return "", false
	}
	return string(b), true
}

func mapEtherealColumnKey(k string) string {
	switch strings.TrimSpace(k) {
	case "title":
		return "title"
	case "firstCreator", "creator":
		return "creators"
	case "date":
		return "date"
	case "year":
		return "year"
	case "itemType":
		return "type"
	case "publicationTitle":
		return "publicationTitle"
	case "publisher":
		return "publisher"
	case "dateAdded":
		return "dateAdded"
	case "dateModified":
		return "dateModified"
	case "numNotes", "zoterostyle-polygon-org-annotation":
		return "notes"
	case "hasAttachment":
		return "att"
	case "zoterostyle-polygon-org-tags":
		return "tags"
	case "zoterostyle-polygon-org-textTags":
		return "tagstext"
	case "zoterostyle-polygon-org-status":
		return "status"
	case "zoterostyle-polygon-org-rating":
		return "rating"
	case "zoterostyle-polygon-org-remark":
		return "remark"
	case "zoterostyle-polygon-org-readTime":
		return "readTime"
	case "zoterostyle-polygon-org-progress":
		return "progress"
	case "zoterostyle-polygon-org-publicationTags", "zoterostyle-polygon-org-IF":
		return "journalRank"
	}
	return ""
}

func countThirdPartyPluginPrefs(all map[string]any) int {
	n := 0
	for k := range all {
		if !strings.HasPrefix(k, "extensions.zotero.") {
			continue
		}
		rest := strings.TrimPrefix(k, "extensions.zotero.")
		if !strings.Contains(rest, ".") {
			continue
		}
		head, _, _ := strings.Cut(rest, ".")
		if isZoteroCorePrefGroup(head) {
			continue
		}
		n++
	}
	return n
}

func isZoteroCorePrefGroup(head string) bool {
	switch strings.ToLower(head) {
	case "sync", "proxy", "export", "import", "feeds", "annotations", "reader",
		"search", "pane", "panes", "debug", "logging", "httpserver", "connector",
		"purge", "filehandler", "openurl", "quickcopy", "translators", "citations",
		"backup", "data", "firstRun", "firstrun", "lastviewedfolder", "note",
		"pdf", "recognize", "tags", "trash", "ui", "autoRenameFiles", "autorenamefiles":
		return true
	}
	return false
}

type xpiManifest struct {
	Name         string `json:"name"`
	Version      string `json:"version"`
	Applications struct {
		Zotero struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		} `json:"zotero"`
		Gecko struct {
			ID string `json:"id"`
		} `json:"gecko"`
	} `json:"applications"`
	BrowserSpecificSettings struct {
		Zotero struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		} `json:"zotero"`
		Gecko struct {
			ID string `json:"id"`
		} `json:"gecko"`
	} `json:"browser_specific_settings"`
}

func scanProfileExtensions(extDir string, allPrefs map[string]any) ([]ProfileExtension, error) {
	entries, err := os.ReadDir(extDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	seen := map[string]bool{}
	var out []ProfileExtension
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".xpi") {
			continue
		}
		full := filepath.Join(extDir, e.Name())
		ext, ok := inspectProfileXPI(full, allPrefs)
		if !ok || seen[ext.ID] {
			continue
		}
		seen[ext.ID] = true
		out = append(out, ext)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Builtin != out[j].Builtin {
			return !out[i].Builtin
		}
		if out[i].Name != out[j].Name {
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func inspectProfileXPI(path string, allPrefs map[string]any) (ProfileExtension, bool) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return ProfileExtension{}, false
	}
	defer zr.Close()

	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[strings.TrimPrefix(filepath.ToSlash(f.Name), "./")] = f
	}
	mfFile, ok := files["manifest.json"]
	if !ok {
		return ProfileExtension{}, false
	}
	rawMF, err := readZipFileLimited(mfFile, 1<<20)
	if err != nil {
		return ProfileExtension{}, false
	}
	var mf xpiManifest
	if err := json.Unmarshal(rawMF, &mf); err != nil {
		return ProfileExtension{}, false
	}

	id := mf.Applications.Zotero.ID
	if id == "" {
		id = mf.BrowserSpecificSettings.Zotero.ID
	}
	if id == "" {
		id = mf.Applications.Gecko.ID
	}
	if id == "" {
		id = mf.BrowserSpecificSettings.Gecko.ID
	}
	if !validXPIID(id) {
		return ProfileExtension{}, false
	}

	name := strings.TrimSpace(mf.Name)
	if strings.HasPrefix(name, "__MSG_") && strings.HasSuffix(name, "__") {
		msgKey := strings.TrimSuffix(strings.TrimPrefix(name, "__MSG_"), "__")
		if resolved := resolveXPIMessage(files, msgKey); resolved != "" {
			name = resolved
		}
	}
	if name == "" || strings.HasPrefix(name, "__MSG_") {
		name = id
	}
	version := mf.Applications.Zotero.Version
	if version == "" {
		version = mf.BrowserSpecificSettings.Zotero.Version
	}
	if version == "" {
		version = mf.Version
	}

	defaultKeys := collectXPIDefaultPrefKeys(files)
	matched := matchPluginPrefs(id, defaultKeys, allPrefs)
	builtin, reason := classifyBuiltinPlugin(id, name)

	return ProfileExtension{
		ID:            id,
		Name:          name,
		Version:       version,
		FilePath:      path,
		Builtin:       builtin,
		BuiltinReason: reason,
		PrefCount:     len(matched),
		Prefs:         matched,
	}, true
}

func validXPIID(id string) bool {
	if strings.TrimSpace(id) == "" {
		return false
	}
	return !strings.ContainsAny(id, "/\\") && !strings.Contains(id, "..")
}

func readZipFileLimited(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, limit))
}

func resolveXPIMessage(files map[string]*zip.File, key string) string {
	candidates := []string{
		"_locales/zh_CN/messages.json",
		"_locales/zh-CN/messages.json",
		"_locales/zh/messages.json",
		"_locales/en/messages.json",
		"_locales/en_US/messages.json",
		"_locales/en-US/messages.json",
	}
	for _, p := range candidates {
		f, ok := files[p]
		if !ok {
			continue
		}
		raw, err := readZipFileLimited(f, 1<<20)
		if err != nil {
			continue
		}
		var msgs map[string]struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &msgs) != nil {
			continue
		}
		if entry, ok := msgs[key]; ok && strings.TrimSpace(entry.Message) != "" {
			return strings.TrimSpace(entry.Message)
		}
	}
	return ""
}

func collectXPIDefaultPrefKeys(files map[string]*zip.File) []string {
	var keys []string
	seen := map[string]bool{}
	for name, f := range files {
		if f.FileInfo().IsDir() {
			continue
		}
		if name == "prefs.js" || (strings.HasPrefix(name, "defaults/preferences/") && strings.HasSuffix(name, ".js")) {
			raw, err := readZipFileLimited(f, 1<<20)
			if err != nil {
				continue
			}
			for k := range ParsePrefsJS(string(raw)) {
				if !seen[k] {
					seen[k] = true
					keys = append(keys, k)
				}
			}
		}
	}
	sort.Strings(keys)
	return keys
}

func matchPluginPrefs(id string, defaultKeys []string, allPrefs map[string]any) map[string]any {
	if len(allPrefs) == 0 {
		return nil
	}
	exact := make(map[string]bool, len(defaultKeys))
	prefixSet := map[string]bool{}
	for _, k := range defaultKeys {
		exact[k] = true
		if p := prefNamespacePrefix(k); p != "" {
			prefixSet[p] = true
		}
	}

	slug := strings.ToLower(id)
	if before, _, ok := strings.Cut(slug, "@"); ok {
		slug = before
	}
	slug = strings.TrimSpace(slug)
	if slug != "" {
		prefixSet["extensions.zotero."+slug+"."] = true
		prefixSet["extensions."+slug+"."] = true
		if trimmed := strings.TrimPrefix(slug, "zotero-"); trimmed != slug && trimmed != "" {
			prefixSet["extensions.zotero."+trimmed+"."] = true
			prefixSet["extensions."+trimmed+"."] = true
		}
	}

	matched := map[string]any{}
	for k, v := range allPrefs {
		if exact[k] {
			matched[k] = v
			continue
		}
		lk := strings.ToLower(k)
		for p := range prefixSet {
			if strings.HasPrefix(lk, p) {
				matched[k] = v
				break
			}
		}
	}
	if len(matched) == 0 {
		return nil
	}
	return matched
}

func prefNamespacePrefix(key string) string {
	lk := strings.ToLower(key)
	switch {
	case strings.HasPrefix(lk, "extensions.zotero."):
		rest := strings.TrimPrefix(lk, "extensions.zotero.")
		head, _, ok := strings.Cut(rest, ".")
		if ok && head != "" && !isZoteroCorePrefGroup(head) {
			return "extensions.zotero." + head + "."
		}
	case strings.HasPrefix(lk, "extensions."):
		rest := strings.TrimPrefix(lk, "extensions.")
		head, _, ok := strings.Cut(rest, ".")
		if ok && head != "" && head != "zotero" {
			return "extensions." + head + "."
		}
	}
	return ""
}

func classifyBuiltinPlugin(id, name string) (bool, string) {
	lid := strings.ToLower(id)
	lname := strings.ToLower(name)
	switch {
	case strings.Contains(lid, "better-bibtex"):
		return true, "Gotero 已原生内置引用键与自动导出 .bib（将直接导入 BBT 引用键）"
	case strings.Contains(lid, "pdftranslate") || strings.Contains(lid, "pdf-translate") ||
		strings.HasPrefix(lid, "translate@") || strings.Contains(lname, "translate for zotero"):
		return true, "Gotero 已原生内置划词翻译、术语库与生词本（将自动接力翻译密钥）"
	case strings.Contains(lid, "zoterostyle") || strings.Contains(lid, "ethereal-style") || strings.Contains(lid, "zotero-style") ||
		strings.Contains(lname, "ethereal style"):
		return true, "Gotero 已原生内置多视图、热力图与进度列（将自动迁移阅读热力图与外观配置）"
	case strings.Contains(lid, "easyscholar") || strings.Contains(lid, "greener") || strings.Contains(lid, "greenfrog") ||
		strings.Contains(lid, "citation-count") || strings.Contains(lid, "citationcount"):
		return true, "Gotero 已原生内置期刊分区与被引次数（将自动接力 easyScholar 密钥）"
	case strings.Contains(lid, "zotero-ocr") || strings.HasPrefix(lid, "ocr@"):
		return true, "Gotero 已原生内置本地 OCR 文字识别"
	case strings.Contains(lid, "zotero-mcp") || strings.HasPrefix(lid, "mcp@"):
		return true, "Gotero 已原生内置 MCP 服务"
	}
	return false, ""
}
