package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func hubFixture(t *testing.T) *App {
	t.Helper()
	a := emptyApp(t)
	book := putBook(t, a, "被引用的书", "Autora", "2001")
	att := attachTestFile(t, a, book.Key, "paper.pdf", testPDFBytes(t))
	attKey, err := a.st.ItemKey(att)
	if err != nil {
		t.Fatal(err)
	}
	addAnnotationItem(t, a, attKey, "时间与空间", "#ffd400", 1, "12")
	addAnnotationItem(t, a, attKey, "", "#ff6666", 2, "13")
	note := saveChildNote(t, a, savedItemID(t, a, book.Key),
		`<div data-schema-version="9"><h1>读书笔记</h1><p>第一段想法。</p></div>`)
	if err := a.st.Exec(`INSERT OR REPLACE INTO tags(item, name, type) VALUES(?, '方法', 0)`, note); err != nil {
		t.Fatal(err)
	}
	a.hub.scope = hubScopeOptions[0]
	a.hub.kind = hubKindOptions[0]
	a.hub.since = hubSinceOptions[0]
	a.hubReload()
	return a
}

func TestNotesHubFilters(t *testing.T) {
	a := hubFixture(t)
	if len(a.hub.rows) != 3 {
		t.Fatalf("rows %d: %+v", len(a.hub.rows), a.hub.rows)
	}
	a.hub.kind = "高亮"
	a.hubReload()
	if len(a.hub.rows) != 1 || a.hub.rows[0].Type != 1 {
		t.Fatalf("highlight filter %+v", a.hub.rows)
	}
	a.hub.kind = hubKindOptions[0]
	a.hub.color = "红色"
	a.hubReload()
	if len(a.hub.rows) != 1 || a.hub.rows[0].Color != "#ff6666" {
		t.Fatalf("color filter %+v", a.hub.rows)
	}
	a.hub.color = ""
	a.hub.query = "第一段"
	a.hubReload()
	if len(a.hub.rows) != 1 || a.hub.rows[0].Kind != "note" {
		t.Fatalf("query filter %+v", a.hub.rows)
	}
	a.hub.query = ""
	a.hub.tag = "方法"
	a.hubReload()
	if len(a.hub.rows) != 1 || a.hub.rows[0].Kind != "note" {
		t.Fatalf("tag filter %+v", a.hub.rows)
	}
	a.hub.tag = ""
}

func TestNotesHubViewShowsGroupsAndRows(t *testing.T) {
	a := hubFixture(t)
	tt := newV1Tester(t, a.notesHubView, 920, 700)
	for range 3 {
		tt.Frame()
	}
	texts := strings.Join(tt.Texts(), " | ")
	for _, want := range []string{"笔记与批注", "被引用的书", "读书笔记", "时间与空间", "高亮", "第 12 页", "复制所选", "导出 Markdown…"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("hub lacks %q: %s", want, texts)
		}
	}
}

func TestNotesHubCopyAndMarkdown(t *testing.T) {
	a := hubFixture(t)
	var note, anno int
	for i, r := range a.hub.rows {
		switch r.Kind {
		case "note":
			note = i
		default:
			if r.Type == 1 {
				anno = i
			}
		}
	}
	chosen := []int{note, anno}
	a.hub.chosen = map[string]bool{}
	for _, i := range chosen {
		a.hub.chosen[hubRowKey(a.hub.rows[i])] = true
	}
	got := a.hubChosenRows()
	if len(got) != 2 {
		t.Fatalf("chosen %d", len(got))
	}
	copied := a.hubCopyText(got)
	for _, want := range []string{"《被引用的书》 Autora · 2001", "笔记：读书笔记", "高亮（第 12 页）：时间与空间"} {
		if !strings.Contains(copied, want) {
			t.Fatalf("copy lacks %q:\n%s", want, copied)
		}
	}
	md := hubMarkdown(got, a.hubDetails(got))
	for _, want := range []string{"# 笔记与批注", "## 《被引用的书》 Autora · 2001", "- **高亮**（第 12 页）：时间与空间", "- **笔记**：读书笔记"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown lacks %q:\n%s", want, md)
		}
	}
}

func TestNotesHubExportsMarkdownFile(t *testing.T) {
	a := hubFixture(t)
	a.hub.chosen = map[string]bool{}
	for _, r := range a.hub.rows {
		a.hub.chosen[hubRowKey(r)] = true
	}
	path := filepath.Join(t.TempDir(), "笔记导出.md")
	a.imp.saveDlg = func(o mygo.SaveDialogOptions) (string, error) { return path, nil }
	if p, err := a.saveDialog(mygo.SaveDialogOptions{}); p == "" && err == nil {
		t.Skip("WP-4b: saveDialog 还是占位")
	}
	a.hubExportMarkdown()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("export: %v (%s)", err, a.hub.msg)
	}
	if !strings.HasPrefix(string(data), "# 笔记与批注") {
		t.Fatalf("export starts %q", string(data[:20]))
	}
	if !strings.Contains(string(data), "第一段想法。") {
		t.Fatalf("export missing note text:\n%s", data)
	}
	a.hub.chosen = map[string]bool{}
	a.hubReload()
}

func TestNotesHubOpenJumpsToSource(t *testing.T) {
	a := hubFixture(t)
	for _, r := range a.hub.rows {
		if r.Kind != "note" {
			continue
		}
		itemID := r.ID
		a.hubOpen(r)
		if a.noteID() != itemID {
			t.Fatalf("opened %d, want %d", a.noteID(), itemID)
		}
		return
	}
	t.Fatal("no note row")
}

func TestNotesHubCurrentItemScope(t *testing.T) {
	a := hubFixture(t)
	group := a.hub.rows[0].GroupID
	a.sig().selID.Set(group)
	a.hub.scope = hubScopeOptions[1]
	a.hubReload()
	if len(a.hub.rows) == 0 {
		t.Fatal("current item scope dropped its rows")
	}
	for _, r := range a.hub.rows {
		if r.GroupID != group {
			t.Fatalf("row out of scope: %+v", r)
		}
	}
}
