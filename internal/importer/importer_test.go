package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/store"
)

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func TestImportMatchesSource(t *testing.T) {
	zotero := filepath.Join(home(), "Zotero")
	if _, err := os.Stat(filepath.Join(zotero, "zotero.sqlite")); err != nil {
		t.Skip("no local zotero library")
	}
	dir := t.TempDir()
	res, err := Run(Options{ZoteroDir: zotero, DataDir: dir, Fresh: true, SkipFiles: true})
	if err != nil {
		t.Fatal(err)
	}

	src, cleanup, err := OpenSourceCopy(zotero)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	dst, err := store.OpenRO(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	counts := []struct {
		name string
		src  string
		dst  string
	}{
		{"items", `SELECT count(*) AS n FROM items`, `SELECT count(*) AS n FROM items`},
		{"notes", `SELECT count(*) AS n FROM itemNotes`, `SELECT count(*) AS n FROM notes`},
		{"annotations", `SELECT count(*) AS n FROM itemAnnotations`, `SELECT count(*) AS n FROM annotations`},
		{"attachments", `SELECT count(*) AS n FROM itemAttachments`, `SELECT count(*) AS n FROM attachments`},
		{"collections", `SELECT count(*) AS n FROM collections`, `SELECT count(*) AS n FROM collections`},
		{"members", `SELECT count(*) AS n FROM collectionItems`, `SELECT count(*) AS n FROM collection_items`},
		{"fields", `SELECT count(*) AS n FROM itemData`, `SELECT count(*) AS n FROM fields`},
		{"creators", `SELECT count(*) AS n FROM itemCreators`, `SELECT count(*) AS n FROM creators`},
		{"tags", `SELECT count(*) AS n FROM itemTags`, `SELECT count(*) AS n FROM tags`},
		{"automatic tags", `SELECT count(*) AS n FROM itemTags WHERE type<>0`, `SELECT count(*) AS n FROM tags WHERE type<>0`},
		{"settings", `SELECT count(*) AS n FROM syncedSettings`, `SELECT count(*) AS n FROM sync_setting`},
		{"relations", `SELECT count(*) AS n FROM itemRelations`, `SELECT count(*) AS n FROM relations`},
		{"saved", `SELECT count(*) AS n FROM savedSearches`, `SELECT count(*) AS n FROM saved_searches`},
		{"deleted", `SELECT count(*) AS n FROM deletedItems`, `SELECT count(*) AS n FROM deleted`},
	}
	for _, c := range counts {
		want := scalar(t, src, c.src)
		got := scalar(t, dst, c.dst)
		if want != got {
			t.Errorf("%s: want %d got %d", c.name, want, got)
		}
	}
	if res.Items != int(scalar(t, src, `SELECT count(*) AS n FROM items`)) {
		t.Errorf("result items %d", res.Items)
	}
}

func scalar(t *testing.T, s *store.Store, q string) int64 {
	t.Helper()
	r, err := s.Query(q)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatal("no rows")
	}
	return r.Int("n")
}

func TestSearchChinese(t *testing.T) {
	zotero := filepath.Join(home(), "Zotero")
	if _, err := os.Stat(filepath.Join(zotero, "zotero.sqlite")); err != nil {
		t.Skip("no local zotero library")
	}
	dir := t.TempDir()
	if _, err := Run(Options{ZoteroDir: zotero, DataDir: dir, Fresh: true, SkipFiles: true}); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var cjk, accented string
	r, err := s.Query(`SELECT title FROM items WHERE deleted=0 AND listable=1 AND title<>'' ORDER BY id LIMIT 4000`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		title := r.Str("title")
		if cjk == "" && hasCJK(title) {
			cjk = title
		}
		if accented == "" && hasAccent(title) {
			accented = title
		}
	}
	if cjk == "" || accented == "" {
		t.Skip("library has no Chinese or accented titles")
	}
	cases := []struct{ q, want string }{
		{firstRunes(cjk, 2), cjk},
		{foldAccents(strings.ToLower(accentWord(accented))), accented},
	}
	for _, c := range cases {
		hits, err := s.Search(c.q, 20)
		if err != nil {
			t.Fatalf("%s: %v", c.q, err)
		}
		found := false
		for _, h := range hits {
			if contains(h.Title, c.want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q: no hit matching a title of %d runes in %d hits", c.q, len([]rune(c.want)), len(hits))
		}
	}
}

func hasCJK(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}

func hasAccent(s string) bool {
	for _, r := range s {
		switch r {
		case 'á', 'é', 'í', 'ó', 'ú', 'ü', 'ñ', 'Á', 'É', 'Í', 'Ó', 'Ú', 'Ü', 'Ñ':
			return true
		}
	}
	return false
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) < n {
		return s
	}
	return string(r[:n])
}

func accentWord(s string) string {
	for _, w := range strings.Fields(s) {
		if hasAccent(w) {
			return w
		}
	}
	return s
}

func foldAccents(s string) string {
	return strings.NewReplacer(
		"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
	).Replace(s)
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
