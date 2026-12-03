package xpi

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/model"
)

func fix1StorePlugin(t *testing.T, st *store.Store) *Plugin {
	t.Helper()
	return openDataPlugin(t, NewStoreLibrary(st, 1))
}

func fix1DeletedFlag(t *testing.T, st *store.Store, id int64) bool {
	t.Helper()
	r, err := st.Query(`SELECT deleted FROM items WHERE id=?`, id)
	if err != nil {
		t.Fatalf("query deleted: %v", err)
	}
	if !r.Next() {
		t.Fatalf("item %d not found", id)
	}
	return r.Int("deleted") != 0
}

func fix1ItemField(t *testing.T, st *store.Store, id int64, name string) string {
	t.Helper()
	r, err := st.Query(`SELECT val FROM fields WHERE item=? AND name=?`, id, name)
	if err != nil {
		t.Fatalf("query field: %v", err)
	}
	if !r.Next() {
		return ""
	}
	return r.Str("val")
}

func TestFix1FirstCreator(t *testing.T) {
	st := openTestStore(t)
	cases := []struct {
		key      string
		itemType string
		creators []model.Creator
		want     string
	}{
		{
			key:      "FIXC0001",
			itemType: "journalArticle",
			creators: []model.Creator{{First: "Ada", Last: "Lovelace", Role: "author"}},
			want:     "Lovelace",
		},
		{
			key:      "FIXC0002",
			itemType: "journalArticle",
			creators: []model.Creator{
				{First: "Ada", Last: "Lovelace", Role: "author"},
				{First: "Charles", Last: "Babbage", Role: "author"},
			},
			want: "Lovelace and Babbage",
		},
		{
			key:      "FIXC0003",
			itemType: "journalArticle",
			creators: []model.Creator{
				{First: "Ada", Last: "Lovelace", Role: "author"},
				{First: "Charles", Last: "Babbage", Role: "author"},
				{First: "Grace", Last: "Hopper", Role: "author"},
			},
			want: "Lovelace et al.",
		},
		{
			key:      "FIXC0004",
			itemType: "journalArticle",
			creators: []model.Creator{{Last: "Zotero Foundation", Role: "author", Mode: 1}},
			want:     "Zotero Foundation",
		},
		{
			key:      "FIXC0005",
			itemType: "book",
			creators: []model.Creator{
				{First: "Ada", Last: "Lovelace", Role: "editor"},
			},
			want: "Lovelace",
		},
	}
	ids := make([]int64, len(cases))
	for i, c := range cases {
		ids[i] = addItem(t, st, 1, c.key, c.itemType, "Title "+c.key)
		if len(c.creators) > 0 {
			if err := st.SetCreators(ids[i], c.creators); err != nil {
				t.Fatalf("set creators %s: %v", c.key, err)
			}
		}
	}
	p := fix1StorePlugin(t, st)
	for i, c := range cases {
		code := fmt.Sprintf(`(function(){var i=Zotero.Items.get(%d);return [i.getField("firstCreator"), i.firstCreator];})()`, ids[i])
		got := evalString(t, p, "JSON.stringify("+code+")")
		want := fmt.Sprintf(`[%q,%q]`, c.want, c.want)
		if got != want {
			t.Errorf("%s firstCreator = %s, want %s", c.key, got, want)
		}
	}
}

func TestFix1DeleteAndRestore(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "FIXD0001", "journalArticle", "Trash me")
	p := fix1StorePlugin(t, st)

	code := fmt.Sprintf(`var it = Zotero.Items.get(%d); it.deleted = true; it.saveTx(); "ok"`, id)
	if got := evalString(t, p, code); got != "ok" {
		t.Fatalf("trash eval = %q", got)
	}
	if !fix1DeletedFlag(t, st, id) {
		t.Fatal("item was not moved to trash")
	}
	if got := evalString(t, p, fmt.Sprintf("String(Zotero.Items.get(%d).deleted)", id)); got != "true" {
		t.Errorf("deleted after trash = %q", got)
	}

	code = fmt.Sprintf(`var it = Zotero.Items.get(%d); it.setField("title", "Restored title"); it.deleted = false; it.saveTx(); "ok"`, id)
	if got := evalString(t, p, code); got != "ok" {
		t.Fatalf("restore eval = %q", got)
	}
	if fix1DeletedFlag(t, st, id) {
		t.Fatal("item was not restored from trash")
	}
	if got := fix1ItemField(t, st, id, "title"); got != "Restored title" {
		t.Errorf("title after restore = %q", got)
	}
	if got := evalString(t, p, fmt.Sprintf("String(Zotero.Items.get(%d).deleted)", id)); got != "false" {
		t.Errorf("deleted after restore = %q", got)
	}
}

func fix1AddAnnotation(t *testing.T, st *store.Store, attKey, annKey, text string) {
	t.Helper()
	a := reader.Annotation{
		Key:     annKey,
		Version: 1,
		Data: reader.AnnotationData{
			Key:                  annKey,
			ItemType:             "annotation",
			ParentItem:           attKey,
			AnnotationType:       "highlight",
			AnnotationText:       text,
			AnnotationColor:      "#ffd400",
			AnnotationPageLabel:  "1",
			AnnotationSortIndex:  "00001|000010|00000",
			AnnotationPosition:   `{"pageIndex":0,"rects":[[1,2,3,4]]}`,
			AnnotationAuthorName: "Ada",
		},
	}
	if err := st.SaveAnnotation(context.Background(), a); err != nil {
		t.Fatalf("save annotation: %v", err)
	}
}

func fix1AnnotationSetup(t *testing.T) (*store.Store, int64, int64, string) {
	t.Helper()
	st := openTestStore(t)
	itemID := addItem(t, st, 1, "FIXA0001", "journalArticle", "Annotated paper")
	pdf := writeTestFile(t, "paper.pdf", "%PDF-1.4")
	attID, err := st.AddAttachment(itemID, pdf, false)
	if err != nil {
		t.Fatalf("add attachment: %v", err)
	}
	attKey, err := st.ItemKey(attID)
	if err != nil {
		t.Fatalf("attachment key: %v", err)
	}
	fix1AddAnnotation(t, st, attKey, "FIXANN01", "original text")
	annID, err := st.ItemIDByKey(1, "FIXANN01")
	if err != nil || annID == 0 {
		t.Fatalf("annotation id = %d, err = %v", annID, err)
	}
	return st, attID, annID, attKey
}

func TestFix1Annotations(t *testing.T) {
	st, attID, annID, _ := fix1AnnotationSetup(t)
	p := fix1StorePlugin(t, st)

	code := fmt.Sprintf(`(function(){
		var anns = Zotero.Items.get(%d).getAnnotations();
		if (anns.length !== 1) return {count: anns.length};
		var a = anns[0];
		return {
			count: anns.length,
			id: a.id,
			isAnnotation: a.isAnnotation(),
			type: a.annotationType,
			text: a.annotationText,
			comment: a.annotationComment,
			color: a.annotationColor,
			page: a.annotationPageLabel,
			sort: a.annotationSortIndex,
			position: a.annotationPosition,
			author: a.annotationAuthorName,
			external: a.annotationIsExternal,
			parentID: a.parentID,
			parentType: a.parentItem ? a.parentItem.itemType : "",
			retrieved: Zotero.Items.get(a.id) ? Zotero.Items.get(a.id).annotationText : ""
		};
	})()`, attID)
	var got map[string]any
	if err := json.Unmarshal([]byte(evalString(t, p, "JSON.stringify("+code+")")), &got); err != nil {
		t.Fatalf("decode annotations: %v", err)
	}
	if got["count"] != 1.0 || got["isAnnotation"] != true || got["type"] != "highlight" {
		t.Fatalf("annotation basics = %v", got)
	}
	if got["text"] != "original text" || got["color"] != "#ffd400" || got["page"] != "1" {
		t.Errorf("annotation fields = %v", got)
	}
	if got["author"] != "Ada" || got["external"] != false || got["id"] != float64(annID) {
		t.Errorf("annotation identity = %v", got)
	}
	if got["parentID"] != float64(attID) || got["parentType"] != "attachment" {
		t.Errorf("annotation parent = %v", got)
	}
	if got["retrieved"] != "original text" {
		t.Errorf("Items.get(annotation) = %v", got["retrieved"])
	}
	if s, _ := got["sort"].(string); s == "" {
		t.Errorf("annotationSortIndex empty")
	}
	if s, _ := got["position"].(string); !strings.Contains(s, "pageIndex") {
		t.Errorf("annotationPosition = %v", got["position"])
	}

	code = fmt.Sprintf(`(function(){
		var a = Zotero.Items.get(%d);
		a.annotationText = "new text";
		a.annotationComment = "a comment";
		a.annotationColor = "#5fb236";
		a.saveTx();
		var b = Zotero.Items.get(%d);
		return {text: b.annotationText, comment: b.annotationComment, color: b.annotationColor};
	})()`, annID, annID)
	var after map[string]string
	if err := json.Unmarshal([]byte(evalString(t, p, "JSON.stringify("+code+")")), &after); err != nil {
		t.Fatalf("decode saved annotation: %v", err)
	}
	if after["text"] != "new text" || after["comment"] != "a comment" || after["color"] != "#5fb236" {
		t.Fatalf("annotation after save = %v", after)
	}
	stored, err := st.Annotation(context.Background(), "FIXANN01")
	if err != nil {
		t.Fatalf("read annotation from store: %v", err)
	}
	if stored.Data.AnnotationText != "new text" || stored.Data.AnnotationComment != "a comment" || stored.Data.AnnotationColor != "#5fb236" {
		t.Fatalf("store annotation = %+v", stored.Data)
	}
	if stored.Data.AnnotationSortIndex != "00001|000010|00000" || stored.Data.AnnotationPageLabel != "1" {
		t.Errorf("annotation side fields lost: %+v", stored.Data)
	}

	if err := st.Exec(`UPDATE items SET deleted=1 WHERE id=?`, annID); err != nil {
		t.Fatalf("mark annotation trashed: %v", err)
	}
	code = fmt.Sprintf(`JSON.stringify([
		Zotero.Items.get(%d).getAnnotations().length,
		Zotero.Items.get(%d).getAnnotations(true).length
	])`, attID, attID)
	if got := evalString(t, p, code); got != "[0,1]" {
		t.Errorf("getAnnotations includeTrashed = %s", got)
	}
	if err := st.Exec(`UPDATE items SET deleted=0 WHERE id=?`, annID); err != nil {
		t.Fatalf("untrash annotation: %v", err)
	}
}

func TestFix1Duplicates(t *testing.T) {
	st := openTestStore(t)
	a := addItem(t, st, 1, "FIXP0001", "journalArticle", "Duplicate Study")
	b := addItem(t, st, 1, "FIXP0002", "journalArticle", "duplicate study")
	c := addItem(t, st, 1, "FIXP0003", "journalArticle", "Unrelated Work")
	p := fix1StorePlugin(t, st)

	code := fmt.Sprintf(`(async function(){
		var dup = new Zotero.Duplicates(1);
		var search = await dup.getSearchObject();
		var ids = await search.search();
		return {
			libraryID: dup.libraryID,
			privateID: dup._libraryID,
			ids: ids,
			setA: dup.getSetItemsByItemID(%d),
			setC: dup.getSetItemsByItemID(%d),
			protos: [
				typeof Zotero.Duplicates.prototype._findDuplicates,
				typeof Zotero.Duplicates.prototype.getSearchObject,
				typeof Zotero.DisjointSetForest.prototype.union,
				typeof Zotero.DisjointSetForest.prototype.find
			]
		};
	})()`, a, c)
	var got struct {
		LibraryID int      `json:"libraryID"`
		PrivateID int      `json:"privateID"`
		IDs       []int64  `json:"ids"`
		SetA      []int64  `json:"setA"`
		SetC      []int64  `json:"setC"`
		Protos    []string `json:"protos"`
	}
	raw := evalPromiseJSON(t, p, code)
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("decode duplicates %s: %v", raw, err)
	}
	if got.LibraryID != 1 || got.PrivateID != 1 {
		t.Errorf("duplicates library = %d/%d", got.LibraryID, got.PrivateID)
	}
	if len(got.IDs) != 2 || got.IDs[0] != a || got.IDs[1] != b {
		t.Errorf("duplicate ids = %v, want [%d %d]", got.IDs, a, b)
	}
	if len(got.SetA) != 2 || got.SetA[0] != a || got.SetA[1] != b {
		t.Errorf("set for %d = %v", a, got.SetA)
	}
	if len(got.SetC) != 0 {
		t.Errorf("singleton set for %d = %v", c, got.SetC)
	}
	for i, kind := range got.Protos {
		if kind != "function" {
			t.Errorf("prototype method %d type = %q", i, kind)
		}
	}

	forest := evalString(t, p, `(function(){
		var f = new Zotero.DisjointSetForest();
		f.union({id: 1}, {id: 2});
		f.union({id: 2}, {id: 3});
		return JSON.stringify({
			found: f.find({id: 3}).id,
			same12: f.sameSet({id: 1}, {id: 2}),
			same13: f.sameSet({id: 1}, {id: 3}),
			same14: f.sameSet({id: 1}, {id: 4}),
			hasParent: Object.prototype.hasOwnProperty.call(f, "parent"),
			hasRank: Object.prototype.hasOwnProperty.call(f, "rank")
		});
	})()`)
	var ds struct {
		Found     int  `json:"found"`
		Same12    bool `json:"same12"`
		Same13    bool `json:"same13"`
		Same14    bool `json:"same14"`
		HasParent bool `json:"hasParent"`
		HasRank   bool `json:"hasRank"`
	}
	if err := json.Unmarshal([]byte(forest), &ds); err != nil {
		t.Fatalf("decode forest %s: %v", forest, err)
	}
	if ds.Found != 1 || !ds.Same12 || !ds.Same13 || ds.Same14 || !ds.HasParent || !ds.HasRank {
		t.Errorf("forest = %+v", ds)
	}

	patched := fmt.Sprintf(`(async function(){
		var orig = Zotero.DisjointSetForest.prototype.union;
		Zotero.DisjointSetForest.prototype.union = function (x, y) {
			if ([x.id, y.id].sort().join(",") === [%d, %d].sort().join(",")) return;
			return orig.call(this, x, y);
		};
		try {
			var dup = new Zotero.Duplicates(1);
			var search = await dup.getSearchObject();
			return await search.search();
		} finally {
			Zotero.DisjointSetForest.prototype.union = orig;
		}
	})()`, a, b)
	if got := evalPromiseJSON(t, p, patched); got != "[]" {
		t.Errorf("patched union duplicates = %s, want []", got)
	}
}

func TestFix1FileOutputStream(t *testing.T) {
	p := startLoopPlugin(t)
	target := filepath.Join(t.TempDir(), "log.txt")
	code := fmt.Sprintf(`(function(){
		var file = Cc["@mozilla.org/file/local;1"].createInstance(Ci.nsIFile);
		file.initWithPath(%q);
		var flags = Ci.nsIFileOutputStream.PR_WRONLY | Ci.nsIFileOutputStream.PR_CREATE_FILE | Ci.nsIFileOutputStream.PR_TRUNCATE;
		var out = Cc["@mozilla.org/network/file-output-stream;1"].createInstance(Ci.nsIFileOutputStream);
		out.init(file, flags, 0o666, 0);
		var conv = Cc["@mozilla.org/intl/converter-output-stream;1"].createInstance(Ci.nsIConverterOutputStream);
		conv.init(out, "UTF-8", 0, 0);
		conv.writeString("first line\n");
		conv.flush();
		conv.close();
		return "ok";
	})()`, target)
	if got := evalString(t, p, code); got != "ok" {
		t.Fatalf("stream eval = %q", got)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read written file: %v", err)
	}
	if string(data) != "first line\n" {
		t.Fatalf("file content = %q", string(data))
	}

	code = fmt.Sprintf(`(function(){
		var file = new FileUtils.File(%q);
		var out = Cc["@mozilla.org/network/file-output-stream;1"].createInstance(Ci.nsIFileOutputStream);
		out.init(file, Ci.nsIFileOutputStream.PR_WRONLY | Ci.nsIFileOutputStream.PR_CREATE_FILE | Ci.nsIFileOutputStream.PR_APPEND, 0o666, 0);
		out.write("second line\n");
		out.close();
		out = Cc["@mozilla.org/network/file-output-stream;1"].createInstance(Ci.nsIFileOutputStream);
		out.init(file, Ci.nsIFileOutputStream.PR_WRONLY | Ci.nsIFileOutputStream.PR_CREATE_FILE | Ci.nsIFileOutputStream.PR_TRUNCATE, 0o666, 0);
		out.write("truncated\n");
		out.close();
		return "ok";
	})()`, target)
	if got := evalString(t, p, code); got != "ok" {
		t.Fatalf("append eval = %q", got)
	}
	data, err = os.ReadFile(target)
	if err != nil {
		t.Fatalf("read appended file: %v", err)
	}
	if string(data) != "truncated\n" {
		t.Fatalf("file content after append/truncate = %q", string(data))
	}
}

func TestFix1ZoplicateAndZotmoovStartup(t *testing.T) {
	dir := os.Getenv("GOTERO_XPI_DIR")
	if dir == "" {
		t.Skip("GOTERO_XPI_DIR 未设置")
	}
	for _, name := range []string{"zoplicate", "zotmoov"} {
		name := name
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name, "plugin.xpi")
			if _, err := os.Stat(path); err != nil {
				t.Skipf("%s 未下载", name)
			}
			st := openTestStore(t)
			addItem(t, st, 1, "FIXS0001", "journalArticle", "Startup probe")
			p, err := Open(path, NewStoreLibrary(st, 1), filepath.Join(t.TempDir(), "prefs.json"))
			if err != nil {
				t.Fatalf("open %s: %v", name, err)
			}
			t.Cleanup(p.Close)
			ctx, cancel := startupCtx(t)
			defer cancel()
			if err := p.Startup(ctx); err != nil {
				t.Fatalf("%s startup: %v\nmissing: %v\nlogs: %v", name, err, p.Missing(), p.Logs())
			}
		})
	}
}
