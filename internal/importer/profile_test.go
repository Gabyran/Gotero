package importer

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gotero/internal/store"
)

func TestParsePrefsJS(t *testing.T) {
	src := `
// Mozilla User Preferences
/* user_pref("ignored.comment", "no"); */
user_pref("extensions.zotero.ZoteroPDFTranslate.secret", "{\"deepl\":\"sk-123:fx\",\"baidu\":\"app1#sec\\n2\"}");
user_pref("extensions.zotero.ZoteroPDFTranslate.translateSource", 'deepl');
user_pref("extensions.zotero.ZoteroPDFTranslate.enableAuto", true);
user_pref("extensions.zotero.dataDir", "C:\\Users\\Alice\\Zotero");
user_pref("extensions.zotero.attachmentRenameFormatString", "{{ firstCreator suffix=\" - \" }}{{ year }}");
user_pref("extensions.zotero.unicode", "中文\u4e2d\u6587\x41\uD83D\uDE00\u{1F4DA}");
user_pref("extensions.zotero.intVal", -42);
user_pref("extensions.zotero.floatVal", 3.5);
user_pref("extensions.zotero.boolFalse", false);
user_pref("extensions.zotero.nullVal", null);
// malformed entry should be skipped cleanly without breaking later entries
user_pref("broken.entry", ???);
pref("extensions.shortdoi.autoretrieve", "long");
`
	got := ParsePrefsJS(src)

	if _, exists := got["ignored.comment"]; exists {
		t.Fatal("commented user_pref should be ignored")
	}
	if v, _ := got["extensions.zotero.ZoteroPDFTranslate.secret"].(string); v != `{"deepl":"sk-123:fx","baidu":"app1#sec\n2"}` {
		t.Fatalf("secret = %q", v)
	}
	var parsedSecret map[string]string
	if err := json.Unmarshal([]byte(got["extensions.zotero.ZoteroPDFTranslate.secret"].(string)), &parsedSecret); err != nil {
		t.Fatalf("nested json unmarshal: %v", err)
	}
	if parsedSecret["baidu"] != "app1#sec\n2" {
		t.Fatalf("nested baidu = %q", parsedSecret["baidu"])
	}
	if v, _ := got["extensions.zotero.ZoteroPDFTranslate.translateSource"].(string); v != "deepl" {
		t.Fatalf("translateSource = %q", v)
	}
	if v, _ := got["extensions.zotero.ZoteroPDFTranslate.enableAuto"].(bool); !v {
		t.Fatalf("enableAuto = %#v", got["extensions.zotero.ZoteroPDFTranslate.enableAuto"])
	}
	if v, _ := got["extensions.zotero.dataDir"].(string); v != `C:\Users\Alice\Zotero` {
		t.Fatalf("dataDir = %q", v)
	}
	if v, _ := got["extensions.zotero.attachmentRenameFormatString"].(string); v != `{{ firstCreator suffix=" - " }}{{ year }}` {
		t.Fatalf("rename = %q", v)
	}
	if v, _ := got["extensions.zotero.unicode"].(string); v != "中文中文A😀📚" {
		t.Fatalf("unicode = %q", v)
	}
	if v, ok := got["extensions.zotero.intVal"].(int64); !ok || v != -42 {
		t.Fatalf("intVal = %#v", got["extensions.zotero.intVal"])
	}
	if v, ok := got["extensions.zotero.floatVal"].(float64); !ok || v != 3.5 {
		t.Fatalf("floatVal = %#v", got["extensions.zotero.floatVal"])
	}
	if v, ok := got["extensions.zotero.boolFalse"].(bool); !ok || v {
		t.Fatalf("boolFalse = %#v", got["extensions.zotero.boolFalse"])
	}
	if v, exists := got["extensions.zotero.nullVal"]; !exists || v != nil {
		t.Fatalf("nullVal = %#v (exists=%v)", v, exists)
	}
	if v, _ := got["extensions.shortdoi.autoretrieve"].(string); v != "long" {
		t.Fatalf("shortdoi = %q", v)
	}
}

func TestDetectZoteroProfilesForPlatforms(t *testing.T) {
	t.Run("darwin", func(t *testing.T) {
		home := t.TempDir()
		p1 := filepath.Join(home, "Library", "Application Support", "Zotero", "Profiles", "aaa.default")
		p2 := filepath.Join(home, "Library", "Application Support", "Zotero", "Profiles", "bbb.work")
		if err := os.MkdirAll(p1, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(p2, 0o755); err != nil {
			t.Fatal(err)
		}
		customData := filepath.Join(home, "CustomZotero")
		if err := os.WriteFile(filepath.Join(p1, "prefs.js"), []byte(`user_pref("extensions.zotero.useDataDir", false);`), 0o644); err != nil {
			t.Fatal(err)
		}
		prefs2 := `user_pref("extensions.zotero.useDataDir", true);` + "\n" +
			`user_pref("extensions.zotero.dataDir", ` + jsonQuote(t, customData) + `);`
		if err := os.WriteFile(filepath.Join(p2, "prefs.js"), []byte(prefs2), 0o644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		_ = os.Chtimes(filepath.Join(p2, "prefs.js"), old, old)

		got := DetectZoteroProfilesFor("darwin", ZoteroEnv{Home: home})
		if len(got) != 2 {
			t.Fatalf("profiles = %v, want 2", got)
		}
		if got[0] != p1 {
			t.Fatalf("newest profile = %s, want %s", got[0], p1)
		}
		// MatchZoteroProfile must pick p2 when customData is selected, even though p1 is newer.
		if matched := MatchZoteroProfile(customData, got); matched != p2 {
			t.Fatalf("matched = %s, want %s", matched, p2)
		}
	})

	t.Run("windows", func(t *testing.T) {
		appData := t.TempDir()
		p := filepath.Join(appData, "Zotero", "Zotero", "Profiles", "win.default")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "prefs.js"), []byte(`user_pref("a", 1);`), 0o644); err != nil {
			t.Fatal(err)
		}
		got := DetectZoteroProfilesFor("windows", ZoteroEnv{AppData: appData})
		if len(got) != 1 || got[0] != p {
			t.Fatalf("windows profiles = %v, want [%s]", got, p)
		}
	})

	t.Run("linux", func(t *testing.T) {
		home := t.TempDir()
		p := filepath.Join(home, ".zotero", "zotero", "lin.default")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "prefs.js"), []byte(`user_pref("a", 1);`), 0o644); err != nil {
			t.Fatal(err)
		}
		got := DetectZoteroProfilesFor("linux", ZoteroEnv{Home: home})
		if len(got) != 1 || got[0] != p {
			t.Fatalf("linux profiles = %v, want [%s]", got, p)
		}
	})
}

func jsonQuote(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeTestXPI(t *testing.T, path string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func makeFakeZoteroProfile(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "zotero-profile")
	extDir := filepath.Join(dir, "extensions")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}

	prefsJS := `// Zotero Profile prefs.js
user_pref("extensions.zotero.ZoteroPDFTranslate.translateSource", "deepl");
user_pref("extensions.zotero.ZoteroPDFTranslate.targetLanguage", "zh-CN");
user_pref("extensions.zotero.ZoteroPDFTranslate.enableAuto", true);
user_pref("extensions.zotero.ZoteroPDFTranslate.secret", "{\"deepl\":\"zot-deepl-secret:fx\",\"baidu\":\"bdapp#bdkey\",\"tencent\":\"txid#txkey\",\"caiyun\":\"cy-tok\",\"openai\":\"sk-openai-1\"}");
user_pref("extensions.zotero.ZoteroPDFTranslate.openai.endpoint", "https://api.example.com/v1");
user_pref("extensions.zotero.ZoteroPDFTranslate.openai.model", "gpt-4o-mini");
user_pref("extensions.zotero.greener.easyscholarKey", "es-zotero-key-777");
user_pref("extensions.zotero.attachmentRenameFormatString", "{{ firstCreator suffix=\" - \" }}{{ year suffix=\" - \" }}{{ title }}");
user_pref("extensions.zotero.autoRenameFiles", true);
user_pref("extensions.zotero.autoRenameFiles.linked", true);
user_pref("extensions.zotero.autoRecognizeFiles", false);
user_pref("extensions.zotero.zotero-reading-list.show_icon", true);
user_pref("extensions.zotero.zotero-reading-list.default_status", "To Read");
user_pref("extensions.shortdoi.autoretrieve", "long");
user_pref("extensions.zotero.zotmoov.dst_dir", "/Users/test/Papers");
user_pref("extensions.zotero.translators.better-bibtex.autoExport.%2Ftmp%2Fall%2Ebib", "{\"path\":\"/tmp/all.bib\",\"type\":\"library\",\"id\":1,\"translatorID\":\"ca65189f-8815-4afe-8c8b-8c7c15f0edca\",\"enabled\":true}");
`
	if err := os.WriteFile(filepath.Join(dir, "prefs.js"), []byte(prefsJS), 0o644); err != nil {
		t.Fatal(err)
	}

	// Built-in plugin: Better BibTeX
	writeTestXPI(t, filepath.Join(extDir, "better-bibtex.xpi"), map[string]string{
		"manifest.json": `{"name":"Better BibTeX for Zotero","version":"6.7.0","applications":{"zotero":{"id":"better-bibtex@test.example"}}}`,
	})
	// Built-in plugin: Translate for Zotero
	writeTestXPI(t, filepath.Join(extDir, "translate.xpi"), map[string]string{
		"manifest.json": `{"name":"Translate for Zotero","version":"2.1.0","applications":{"zotero":{"id":"zoteropdftranslate@test.example"}}}`,
	})
	// Relayable plugin: Reading List (with localized name + prefs.js)
	writeTestXPI(t, filepath.Join(extDir, "reading-list.xpi"), map[string]string{
		"manifest.json":                `{"name":"__MSG_extName__","version":"1.5.0","applications":{"zotero":{"id":"zotero-reading-list@test.example"}}}`,
		"_locales/zh_CN/messages.json": `{"extName":{"message":"阅读列表"}}`,
		"prefs.js":                     `pref("extensions.zotero.zotero-reading-list.show_icon", false);`,
	})
	// Relayable plugin: ShortDOI
	writeTestXPI(t, filepath.Join(extDir, "shortdoi.xpi"), map[string]string{
		"manifest.json":              `{"name":"ShortDOI","version":"1.4.2","applications":{"zotero":{"id":"shortdoi@test.example"}}}`,
		"defaults/preferences/sd.js": `pref("extensions.shortdoi.autoretrieve", "none");`,
	})
	// Relayable plugin: ZotMoov
	writeTestXPI(t, filepath.Join(extDir, "zotmoov.xpi"), map[string]string{
		"manifest.json": `{"name":"ZotMoov","version":"1.2.0","applications":{"zotero":{"id":"zotmoov@test.example"}}}`,
	})

	return dir
}

type dirSnapshot map[string]string

func snapshotDir(t *testing.T, root string) dirSnapshot {
	t.Helper()
	snap := dirSnapshot{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			snap[rel] = "dir"
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		snap[rel] = hex.EncodeToString(sum[:]) + "|" + info.ModTime().UTC().Format(time.RFC3339Nano)
		return nil
	})
	if err != nil {
		t.Fatalf("snapshotDir(%s): %v", root, err)
	}
	return snap
}

func assertSnapshotUnchanged(t *testing.T, label string, before, after dirSnapshot) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("%s changed entry count: before=%d after=%d", label, len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("%s modified %q: before=%q after=%q", label, k, v, after[k])
		}
	}
}

func TestProbeProfileMapsPrefsAndClassifiesXPIs(t *testing.T) {
	profileDir := makeFakeZoteroProfile(t)
	before := snapshotDir(t, profileDir)

	ps, err := ProbeProfile(profileDir)
	if err != nil {
		t.Fatalf("ProbeProfile: %v", err)
	}
	assertSnapshotUnchanged(t, "profileDir", before, snapshotDir(t, profileDir))

	if !ps.HasRelayData() {
		t.Fatal("expected HasRelayData() == true")
	}
	byTarget := map[string]RelayedPref{}
	for _, p := range ps.MappedPrefs {
		byTarget[p.TargetKey] = p
		if p.Secret && p.Value != "" && p.Label == p.Value {
			t.Errorf("secret pref %q leaked value into label", p.TargetKey)
		}
	}
	wantPrefs := map[string]string{
		"langtr.service":             "deepl",
		"langtr.to":                  "zh-CN",
		"langtr.autoSelect":          "true",
		"langtr.key.deepl.key":       "zot-deepl-secret:fx",
		"langtr.key.baidu.appid":     "bdapp",
		"langtr.key.baidu.key":       "bdkey",
		"langtr.key.tencent.secretid":  "txid",
		"langtr.key.tencent.secretkey": "txkey",
		"langtr.key.caiyun.token":    "cy-tok",
		"langtr.key.openai.key":      "sk-openai-1",
		"langtr.key.openai.baseurl":  "https://api.example.com/v1",
		"langtr.key.openai.model":    "gpt-4o-mini",
		"jrank.easyscholarKey":       "es-zotero-key-777",
		"attachmentRenameTemplate":   `{{ firstCreator suffix=" - " }}{{ year suffix=" - " }}{{ title }}`,
		"autoRenameFiles":            "true",
		"autoRenameFiles.linked":     "true",
		"autoRecognizeFiles":         "false",
	}
	for k, want := range wantPrefs {
		got, ok := byTarget[k]
		if !ok {
			t.Errorf("missing mapped pref %q", k)
			continue
		}
		if got.Value != want {
			t.Errorf("mapped pref %q = %q, want %q", k, got.Value, want)
		}
	}

	relayable := ps.RelayableExtensions()
	builtins := ps.BuiltinExtensions()
	if len(relayable) != 3 {
		t.Fatalf("relayable extensions = %d (%+v), want 3", len(relayable), relayable)
	}
	if len(builtins) != 2 {
		t.Fatalf("builtin extensions = %d (%+v), want 2", len(builtins), builtins)
	}

	extByID := map[string]ProfileExtension{}
	for _, ext := range ps.Extensions {
		extByID[ext.ID] = ext
	}
	rl := extByID["zotero-reading-list@test.example"]
	if rl.Name != "阅读列表" {
		t.Errorf("localized name = %q, want 阅读列表", rl.Name)
	}
	if rl.PrefCount != 2 {
		t.Errorf("reading-list PrefCount = %d, want 2 (%+v)", rl.PrefCount, rl.Prefs)
	}
	sd := extByID["shortdoi@test.example"]
	if sd.PrefCount != 1 || sd.Prefs["extensions.shortdoi.autoretrieve"] != "long" {
		t.Errorf("shortdoi prefs = %+v", sd.Prefs)
	}
}

func TestMigrateWithProfileRelayAndReadOnlyGuarantee(t *testing.T) {
	zoteroDir := fakeZotero(t)
	profileDir := makeFakeZoteroProfile(t)

	beforeZotero := snapshotDir(t, zoteroDir)
	beforeProfile := snapshotDir(t, profileDir)

	dst := filepath.Join(t.TempDir(), "gotero")
	// Pre-populate Gotero with a local DeepL key and an existing plugin pref key to verify non-clobbering precedence.
	if err := os.MkdirAll(filepath.Join(dst, "extensions", "prefs"), 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetPref("langtr.key.deepl.key", "gotero-existing-deepl"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	existingRLPrefs := filepath.Join(dst, "extensions", "prefs", url.PathEscape("zotero-reading-list@test.example")+".json")
	if err := os.WriteFile(existingRLPrefs, []byte(`{"extensions.zotero.zotero-reading-list.default_status":"Already Reading"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Migrate(context.Background(), MigrateOptions{
		ZoteroDir:         zoteroDir,
		DataDir:           dst,
		Replace:           true,
		ProfileDir:        profileDir,
		RelayProfile:      true,
		RelayExtensionIDs: []string{"zotero-reading-list@test.example", "shortdoi@test.example"},
	})
	if err != nil {
		t.Fatalf("Migrate with profile relay failed: %v", err)
	}

	// Strictly read-only verification for both source directories!
	assertSnapshotUnchanged(t, "zoteroDir", beforeZotero, snapshotDir(t, zoteroDir))
	assertSnapshotUnchanged(t, "profileDir", beforeProfile, snapshotDir(t, profileDir))

	if res.RelayedExtensions != 2 {
		t.Fatalf("RelayedExtensions = %d, want 2", res.RelayedExtensions)
	}
	if res.RelayedPrefs < 10 {
		t.Fatalf("RelayedPrefs = %d, want >= 10", res.RelayedPrefs)
	}
	if res.RelayedPluginPrefs != 2 {
		// 1 new key for reading-list (default_status preserved from local) + 1 new key for shortdoi
		t.Fatalf("RelayedPluginPrefs = %d, want 2", res.RelayedPluginPrefs)
	}

	// Verify Gotero DB prefs: local DeepL key kept, missing keys relayed from Profile.
	newDB, err := store.OpenRO(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer newDB.Close()
	if got := newDB.Pref("langtr.key.deepl.key", ""); got != "gotero-existing-deepl" {
		t.Errorf("local deepl key overwritten: got %q", got)
	}
	if got := newDB.Pref("jrank.easyscholarKey", ""); got != "es-zotero-key-777" {
		t.Errorf("relayed easyscholarKey = %q", got)
	}
	if got := newDB.Pref("langtr.key.baidu.appid", ""); got != "bdapp" {
		t.Errorf("relayed baidu appid = %q", got)
	}
	if got := newDB.Pref("autobib.targets", ""); !strings.Contains(got, `"path":"/tmp/all.bib"`) || !strings.Contains(got, `"format":"bibtex"`) {
		t.Errorf("relayed autobib targets = %q", got)
	}
	if got := newDB.Pref("attachmentRenameTemplate", ""); got != `{{ firstCreator suffix=" - " }}{{ year suffix=" - " }}{{ title }}` {
		t.Errorf("relayed rename template = %q", got)
	}

	// Verify selected XPIs copied and unselected/built-in XPIs NOT copied.
	for _, id := range []string{"zotero-reading-list@test.example", "shortdoi@test.example"} {
		if _, err := os.Stat(filepath.Join(dst, "extensions", url.PathEscape(id)+".xpi")); err != nil {
			t.Errorf("selected XPI %s missing: %v", id, err)
		}
	}
	for _, id := range []string{"zotmoov@test.example", "better-bibtex@test.example", "zoteropdftranslate@test.example"} {
		if _, err := os.Stat(filepath.Join(dst, "extensions", url.PathEscape(id)+".xpi")); !os.IsNotExist(err) {
			t.Errorf("unselected or builtin XPI %s should not be copied", id)
		}
	}

	// Verify reading-list prefs merged without clobbering existing Gotero key!
	rawRL, err := os.ReadFile(filepath.Join(dst, "extensions", "prefs", url.PathEscape("zotero-reading-list@test.example")+".json"))
	if err != nil {
		t.Fatalf("read reading-list prefs: %v", err)
	}
	var rlPrefs map[string]any
	if err := json.Unmarshal(rawRL, &rlPrefs); err != nil {
		t.Fatal(err)
	}
	if rlPrefs["extensions.zotero.zotero-reading-list.default_status"] != "Already Reading" {
		t.Errorf("existing plugin pref overwritten: %+v", rlPrefs)
	}
	if rlPrefs["extensions.zotero.zotero-reading-list.show_icon"] != true {
		t.Errorf("relayed plugin pref missing: %+v", rlPrefs)
	}
}
