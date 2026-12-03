package xpi

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/store"
	"gotero/model"
)

func openDataPlugin(t *testing.T, lib Library) *Plugin {
	t.Helper()
	src := filepath.Join(t.TempDir(), "data-plugin.xpi")
	writeXPI(t, src, "data@test", "Data", `function install(){} function startup(){} function shutdown(){} function uninstall(){}`)
	p, err := Open(src, lib, filepath.Join(t.TempDir(), "prefs.json"))
	if err != nil {
		t.Fatalf("open data plugin: %v", err)
	}
	t.Cleanup(p.Close)
	ctx, cancel := startupCtx(t)
	defer cancel()
	if err := p.Startup(ctx); err != nil {
		t.Fatalf("startup data plugin: %v\nmissing: %v\nlogs: %v", err, p.Missing(), p.Logs())
	}
	return p
}

func dataEvalJSON(t *testing.T, p *Plugin, code string) string {
	t.Helper()
	return evalString(t, p, "JSON.stringify("+code+")")
}

func expectJSON(t *testing.T, p *Plugin, code, want string) {
	t.Helper()
	if got := dataEvalJSON(t, p, code); got != want {
		t.Fatalf("%s = %s, want %s", code, got, want)
	}
}

func evalPromiseJSON(t *testing.T, p *Plugin, code string) string {
	t.Helper()
	setup := `globalThis.__dataDone = false; globalThis.__dataResult = "";
		Promise.resolve(` + code + `).then(function (v) {
			globalThis.__dataResult = JSON.stringify(v);
			globalThis.__dataDone = true;
		}, function (e) {
			globalThis.__dataResult = JSON.stringify({error: String(e)});
			globalThis.__dataDone = true;
		});
		"ok"`
	if got := evalString(t, p, setup); got != "ok" {
		t.Fatalf("promise setup = %q", got)
	}
	waitGlobal(t, p, "__dataDone", "true")
	return evalString(t, p, "String(globalThis.__dataResult)")
}

func jsonUnmarshal(raw string, v any) error {
	return json.Unmarshal([]byte(raw), v)
}

func writeTestFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestDataItemReads(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "DATA0001", "journalArticle", "A Study")
	if err := st.SetCreators(id, []model.Creator{
		{First: "Ada", Last: "Lovelace", Role: "author"},
		{Last: "Babbage", Role: "editor"},
	}); err != nil {
		t.Fatalf("set creators: %v", err)
	}
	if err := st.SetTags(id, []string{"alpha", "beta"}); err != nil {
		t.Fatalf("set tags: %v", err)
	}
	if err := st.SetField(id, "DOI", "10.1000/x"); err != nil {
		t.Fatalf("set doi: %v", err)
	}
	collID, err := st.CreateCollectionIn(1, "Reading", 0)
	if err != nil {
		t.Fatalf("create collection: %v", err)
	}
	if _, err := st.AddToCollection(collID, []int64{id}); err != nil {
		t.Fatalf("add to collection: %v", err)
	}
	noteID, err := st.NewNote(id, 0)
	if err != nil {
		t.Fatalf("new note: %v", err)
	}
	if err := st.SaveNote(noteID, "<p>Note body</p>"); err != nil {
		t.Fatalf("save note: %v", err)
	}
	pdf := writeTestFile(t, "paper.pdf", "%PDF-1.4")
	attID, err := st.AddAttachment(id, pdf, false)
	if err != nil {
		t.Fatalf("add attachment: %v", err)
	}
	otherID := addItem(t, st, 1, "DATA0002", "book", "Other")
	if err := st.AddRelated(id, otherID); err != nil {
		t.Fatalf("add related: %v", err)
	}

	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	item := fmt.Sprintf("Zotero.Items.get(%d)", id)
	checks := []struct{ code, want string }{
		{item + ".id", fmt.Sprint(id)},
		{item + ".key", `"DATA0001"`},
		{item + ".libraryID", "1"},
		{item + ".itemType", `"journalArticle"`},
		{item + ".itemTypeID", fmt.Sprint(dataEvalJSON(t, p, `Zotero.ItemTypes.getID("journalArticle")`))},
		{item + ".deleted", "false"},
		{item + ".parentID", "0"},
		{item + ".parentItem", "null"},
		{item + ".isTopLevelItem()", "true"},
		{item + ".topLevelItem.id", fmt.Sprint(id)},
		{item + ".isRegularItem()", "true"},
		{item + ".isAttachment()", "false"},
		{item + ".isNote()", "false"},
		{item + ".isAnnotation()", "false"},
		{item + ".isEditable()", "true"},
		{item + ".numCreators()", "2"},
		{item + ".getCreator(0).lastName", `"Lovelace"`},
		{item + ".getCreator(1).creatorType", `"editor"`},
		{item + ".getCreators().length", "2"},
		{item + `.getField("title")`, `"A Study"`},
		{item + `.getField("DOI")`, `"10.1000/x"`},
		{item + `.getField("year")`, `""`},
		{item + `.getTags().length`, "2"},
		{item + `.getTags()[0].tag`, `"alpha"`},
		{item + ".getCollections()", fmt.Sprintf("[%d]", collID)},
		{item + ".inCollection(" + fmt.Sprint(collID) + ")", "true"},
		{item + ".getNotes()", fmt.Sprintf("[%d]", noteID)},
		{item + ".numNotes()", "1"},
		{item + ".getAttachments()", fmt.Sprintf("[%d]", attID)},
		{item + ".numAttachments()", "1"},
		{item + ".getBestAttachment().id", fmt.Sprint(attID)},
		{item + ".getBestAttachments().length", "1"},
		{item + `.getRelationsByPredicate("dc:relation").length`, "1"},
		{item + ".getDisplayTitle()", `"A Study"`},
		{item + `.toJSON().itemType`, `"journalArticle"`},
		{fmt.Sprintf("Zotero.Items.get(%d).getNote()", noteID), `"<p>Note body</p>"`},
		{fmt.Sprintf("Zotero.Items.get(%d).isNote()", noteID), "true"},
		{fmt.Sprintf("Zotero.Items.get(%d).parentID", noteID), fmt.Sprint(id)},
		{fmt.Sprintf("Zotero.Items.get(%d).isAttachment()", attID), "true"},
		{fmt.Sprintf("Zotero.Items.get(%d).isPDFAttachment()", attID), "true"},
		{fmt.Sprintf("Zotero.Items.get(%d).attachmentContentType", attID), `"application/pdf"`},
		{fmt.Sprintf("Zotero.Items.get(%d).attachmentLinkMode", attID), "0"},
		{fmt.Sprintf("Zotero.Items.get(%d).attachmentFilename", attID), `"paper.pdf"`},
		{fmt.Sprintf("Zotero.Items.get(%d).fileExists()", attID), "true"},
		{fmt.Sprintf("Zotero.Items.get(%d).getFilePath().indexOf(\"paper.pdf\") >= 0", attID), "true"},
		{fmt.Sprintf("Zotero.Items.get(%d).attachmentHash.length", attID), "32"},
		{"Zotero.Items.getByLibraryAndKey(1, \"DATA0001\").id", fmt.Sprint(id)},
		{"Zotero.Items.getIDFromLibraryAndKey(1, \"DATA0001\")", fmt.Sprint(id)},
		{"Zotero.Items.getByLibraryAndKey(1, \"NOPE0001\")", "false"},
	}
	for _, c := range checks {
		expectJSON(t, p, c.code, c.want)
	}
	if got := dataEvalJSON(t, p, fmt.Sprintf("Zotero.Items.get(%d).getFilePath()", attID)); !strings.Contains(got, "paper.pdf") {
		t.Errorf("getFilePath = %s, want paper.pdf", got)
	}
}

func TestDataItemWrites(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "WRIT0001", "journalArticle", "Before")
	collA, err := st.CreateCollectionIn(1, "A", 0)
	if err != nil {
		t.Fatalf("collection A: %v", err)
	}
	collB, err := st.CreateCollectionIn(1, "B", 0)
	if err != nil {
		t.Fatalf("collection B: %v", err)
	}
	noteID, err := st.NewNote(id, 0)
	if err != nil {
		t.Fatalf("note: %v", err)
	}
	otherID := addItem(t, st, 1, "WRIT0002", "book", "Other")

	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	code := fmt.Sprintf(`
		var item = Zotero.Items.get(%d);
		item.setField("title", "After");
		item.setField("DOI", "10.5555/w");
		item.saveTx();
		item.setCreators([{firstName: "Grace", lastName: "Hopper", creatorType: "author"}]);
		item.addTag("gamma");
		item.saveTx();
		item.addToCollection(%d);
		item.setCollections([%d]);
		var note = Zotero.Items.get(%d);
		note.setNote("<p>Changed note</p>");
		item.addRelation("dc:replaces", "http://zotero.org/users/1/items/ZZZZZZZZ");
		"ok"`, id, collB, collA, noteID)
	if got := evalString(t, p, code); got != "ok" {
		t.Fatalf("write code = %q", got)
	}

	data, err := st.ItemData(id)
	if err != nil {
		t.Fatalf("item data: %v", err)
	}
	if got, _ := data["title"].(string); got != "After" {
		t.Errorf("title = %q, want After", got)
	}
	if got, _ := data["DOI"].(string); got != "10.5555/w" {
		t.Errorf("DOI = %q, want 10.5555/w", got)
	}
	rec, ok := NewStoreLibrary(st, 1).ItemRecord(id)
	if !ok {
		t.Fatalf("item record missing")
	}
	if len(rec.Creators) != 1 || rec.Creators[0].LastName != "Hopper" {
		t.Errorf("creators = %+v", rec.Creators)
	}
	if !dataContainsString(rec.Tags, "gamma") {
		t.Errorf("tags = %v, want gamma", rec.Tags)
	}
	if len(rec.Collections) != 1 || rec.Collections[0] != collA {
		t.Errorf("collections = %v, want [%d]", rec.Collections, collA)
	}
	if rel := rec.Relations["dc:replaces"]; len(rel) != 1 || rel[0] != "http://zotero.org/users/1/items/ZZZZZZZZ" {
		t.Errorf("relations = %v", rec.Relations)
	}
	saved, err := st.Note(noteID)
	if err != nil {
		t.Fatalf("note: %v", err)
	}
	if saved.HTML != "<p>Changed note</p>" {
		t.Errorf("note html = %q", saved.HTML)
	}

	change := fmt.Sprintf(`
		var item = Zotero.Items.get(%d);
		item.itemType = "book";
		item.saveTx();
		item.setField("title", "Moved");
		item.saveTx();
		"ok"`, id)
	if got := evalString(t, p, change); got != "ok" {
		t.Fatalf("type change = %q", got)
	}
	raw, err := st.ItemData(id)
	if err != nil {
		t.Fatalf("item data: %v", err)
	}
	if got, _ := raw["itemType"].(string); got != "book" {
		t.Errorf("itemType = %q, want book", got)
	}
	if got, _ := raw["title"].(string); got != "Moved" {
		t.Errorf("title = %q, want Moved", got)
	}

	link := writeTestFile(t, "linked.pdf", "%PDF-1.4")
	attID, err := st.AddAttachment(id, link, true)
	if err != nil {
		t.Fatalf("link attachment: %v", err)
	}
	rep := fmt.Sprintf(`
		var att = Zotero.Items.get(%d);
		att.attachmentPath = %q;
		att.saveTx();
		var item = Zotero.Items.get(%d);
		Zotero.Items.trashTx([%d]);
		"ok"`, attID, link, id, otherID)
	if got := evalString(t, p, rep); got != "ok" {
		t.Fatalf("attach/trash = %q", got)
	}
	row, err := st.Query(`SELECT path FROM attachments WHERE item=?`, attID)
	if err != nil || !row.Next() {
		t.Fatalf("attachment row: %v", err)
	}
	if got := row.Str("path"); !strings.Contains(got, "linked.pdf") {
		t.Errorf("attachment path = %q", got)
	}
	if _, ok := NewStoreLibrary(st, 1).ItemRecord(otherID); !ok {
		t.Fatalf("trashed item missing")
	}
	if r, err := st.Query(`SELECT deleted FROM items WHERE id=?`, otherID); err != nil || !r.Next() || r.Int("deleted") != 1 {
		t.Errorf("item %d not trashed", otherID)
	}
}

func dataContainsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func TestDataCreateItemAndNotes(t *testing.T) {
	st := openTestStore(t)
	collID, err := st.CreateCollectionIn(1, "Inbox", 0)
	if err != nil {
		t.Fatalf("collection: %v", err)
	}
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	code := fmt.Sprintf(`
		var item = new Zotero.Item("book");
		item.libraryID = 1;
		item.setField("title", "Created Book");
		item.setField("publisher", "Manor");
		item.setCreators([{firstName: "Alan", lastName: "Turing", creatorType: "author"}]);
		item.addTag("newtag");
		item.addToCollection(%d);
		item.saveTx();
		var note = new Zotero.Item("note");
		note.libraryID = 1;
		note.setNote("<p>Child note</p>");
		note.parentID = item.id;
		note.saveTx();
		JSON.stringify({id: item.id, noteID: note.id, key: item.key, parent: note.parentID,
			notes: item.getNotes().length, type: Zotero.ItemTypes.getName(item.itemTypeID)})
	`, collID)
	got := evalString(t, p, code)
	var out struct {
		ID     int64  `json:"id"`
		NoteID int64  `json:"noteID"`
		Key    string `json:"key"`
		Parent int64  `json:"parent"`
		Notes  int    `json:"notes"`
		Type   string `json:"type"`
	}
	if err := jsonUnmarshal(got, &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if out.ID == 0 || out.Key == "" || out.Type != "book" {
		t.Fatalf("created = %+v", out)
	}
	rec, ok := NewStoreLibrary(st, 1).ItemRecord(out.ID)
	if !ok {
		t.Fatalf("created item %d missing", out.ID)
	}
	if rec.ItemType != "book" || rec.Fields["title"] != "Created Book" || rec.Fields["publisher"] != "Manor" {
		t.Errorf("record = %+v", rec)
	}
	if len(rec.Creators) != 1 || rec.Creators[0].LastName != "Turing" {
		t.Errorf("creators = %+v", rec.Creators)
	}
	if !dataContainsString(rec.Tags, "newtag") {
		t.Errorf("tags = %v", rec.Tags)
	}
	if len(rec.Collections) != 1 || rec.Collections[0] != collID {
		t.Errorf("collections = %v, want [%d]", rec.Collections, collID)
	}
	if out.NoteID == 0 || out.Parent != out.ID {
		t.Fatalf("note = %+v", out)
	}
	note, err := st.Note(out.NoteID)
	if err != nil {
		t.Fatalf("note: %v", err)
	}
	if note.HTML != "<p>Child note</p>" || note.Parent != out.ID {
		t.Errorf("note = %+v", note)
	}
	if out.Notes != 1 {
		t.Errorf("notes = %d, want 1", out.Notes)
	}
	expectJSON(t, p, fmt.Sprintf("Zotero.Items.get(%d).getNotes().length", out.ID), "1")
}

func TestDataCollections(t *testing.T) {
	st := openTestStore(t)
	itemID := addItem(t, st, 1, "COLL0001", "book", "Filed")
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	code := `
		var parent = new Zotero.Collection();
		parent.name = "Parent";
		parent.libraryID = 1;
		parent.saveTx();
		var child = new Zotero.Collection();
		child.name = "Child";
		child.libraryID = 1;
		child.parentID = parent.id;
		child.saveTx();
		parent.addItem(` + fmt.Sprint(itemID) + `);
		JSON.stringify({id: parent.id, childID: child.id, key: parent.key,
			childCollections: parent.getChildCollections().length,
			hasChildCollections: parent.hasChildCollections(),
			childItems: parent.getChildItems(),
			hasChildItems: parent.hasChildItems(),
			hasItem: parent.hasItem(` + fmt.Sprint(itemID) + `),
			byParent: Zotero.Collections.getByParent(parent.id).length,
			byLibrary: Zotero.Collections.getByLibrary(1).length,
			byKey: Zotero.Collections.getByLibraryAndKey(1, parent.key).id,
			descendents: parent.getDescendents().length})
	`
	got := evalString(t, p, code)
	var out struct {
		ID                  int64   `json:"id"`
		ChildID             int64   `json:"childID"`
		Key                 string  `json:"key"`
		ChildCollections    int     `json:"childCollections"`
		HasChildCollections bool    `json:"hasChildCollections"`
		ChildItems          []int64 `json:"childItems"`
		HasChildItems       bool    `json:"hasChildItems"`
		HasItem             bool    `json:"hasItem"`
		ByParent            int     `json:"byParent"`
		ByLibrary           int     `json:"byLibrary"`
		ByKey               int64   `json:"byKey"`
		Descendents         int     `json:"descendents"`
	}
	if err := jsonUnmarshal(got, &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if out.ID == 0 || out.ChildID == 0 || out.Key == "" {
		t.Fatalf("created collections = %+v", out)
	}
	if out.ChildCollections != 1 || !out.HasChildCollections || out.ByParent != 1 {
		t.Errorf("child collections = %+v", out)
	}
	if len(out.ChildItems) != 1 || out.ChildItems[0] != itemID || !out.HasChildItems || !out.HasItem {
		t.Errorf("child items = %+v", out)
	}
	if out.ByLibrary < 2 || out.ByKey != out.ID || out.Descendents != 1 {
		t.Errorf("queries = %+v", out)
	}
	if ids, err := st.ItemCollections(itemID); err != nil || len(ids) != 1 || ids[0] != out.ID {
		t.Errorf("store collections = %v, err = %v", ids, err)
	}
	rename := fmt.Sprintf(`
		var c = Zotero.Collections.get(%d);
		c.name = "Renamed";
		c.saveTx();
		c.removeItem(%d);
		JSON.stringify({name: Zotero.Collections.get(%d).name, items: c.getChildItems().length})
	`, out.ID, itemID, out.ID)
	got = evalString(t, p, rename)
	var renamed struct {
		Name  string `json:"name"`
		Items int    `json:"items"`
	}
	if err := jsonUnmarshal(got, &renamed); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if renamed.Name != "Renamed" || renamed.Items != 0 {
		t.Errorf("renamed = %+v", renamed)
	}
	evalString(t, p, fmt.Sprintf("Zotero.Collections.get(%d).eraseTx(); \"ok\"", out.ID))
	if c, ok := NewStoreLibrary(st, 1).CollectionRecord(out.ID); ok || c != nil {
		t.Errorf("collection %d still exists", out.ID)
	}
}

func TestDataLibraries(t *testing.T) {
	st := openTestStore(t)
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	code := `JSON.stringify({
		user: Zotero.Libraries.userLibraryID,
		name: Zotero.Libraries.getName(Zotero.Libraries.userLibraryID),
		type: Zotero.Libraries.getType(Zotero.Libraries.userLibraryID),
		exists: Zotero.Libraries.exists(Zotero.Libraries.userLibraryID),
		all: Zotero.Libraries.getAll().length,
		libID: Zotero.Libraries.get(Zotero.Libraries.userLibraryID).libraryID,
		editable: Zotero.Libraries.isEditable(Zotero.Libraries.userLibraryID),
		filesEditable: Zotero.Libraries.isFilesEditable(Zotero.Libraries.userLibraryID),
		hasTrash: Zotero.Libraries.hasTrash(Zotero.Libraries.userLibraryID),
		missing: Zotero.Libraries.get(99)
	})`
	var out struct {
		User          int    `json:"user"`
		Name          string `json:"name"`
		Type          string `json:"type"`
		Exists        bool   `json:"exists"`
		All           int    `json:"all"`
		LibID         int    `json:"libID"`
		Editable      bool   `json:"editable"`
		FilesEditable bool   `json:"filesEditable"`
		HasTrash      bool   `json:"hasTrash"`
		Missing       any    `json:"missing"`
	}
	got := evalString(t, p, code)
	if err := jsonUnmarshal(got, &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if out.User != 1 || out.LibID != 1 || out.Type != "user" || !out.Exists || out.All != 1 {
		t.Errorf("libraries = %+v", out)
	}
	if out.Name == "" || !out.Editable || !out.FilesEditable || !out.HasTrash {
		t.Errorf("library flags = %+v", out)
	}
	if out.Missing != false {
		t.Errorf("missing library = %v", out.Missing)
	}
}

func TestDataAttachments(t *testing.T) {
	st := openTestStore(t)
	itemID := addItem(t, st, 1, "ATTX0001", "book", "Parent Book")
	collID, err := st.CreateCollectionIn(1, "Files", 0)
	if err != nil {
		t.Fatalf("collection: %v", err)
	}
	pdf := writeTestFile(t, "attachment.pdf", "%PDF-1.4 data")
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	code := fmt.Sprintf(`(async function () {
		var imported = await Zotero.Attachments.importFromFile({file: %q, parentItemID: %d});
		var linked = await Zotero.Attachments.linkFromFile({file: %q, parentItemID: %d});
		var standalone = await Zotero.Attachments.importFromFile({file: %q, collections: [%d]});
		var web = await Zotero.Attachments.linkFromURL({url: "https://example.org/x", parentItemID: %d, title: "Link"});
		return {
			imported: imported.id,
			importedPath: imported.getFilePath(),
			exists: imported.fileExists(),
			linkMode: imported.attachmentLinkMode,
			contentType: imported.attachmentContentType,
			linked: linked.id,
			linkedMode: linked.attachmentLinkMode,
			linkedPath: linked.attachmentPath,
			standalone: standalone.id,
			standaloneParent: standalone.parentID,
			standaloneCollections: standalone.getCollections(),
			web: web.id,
			webMode: web.attachmentLinkMode,
			isWeb: web.isWebAttachment(),
			webPath: web.getFilePath(),
			storageDir: Zotero.Attachments.getStorageDirectory().path,
			storageKeyDir: Zotero.Attachments.getStorageDirectoryByLibraryAndKey(1, imported.key).path,
			total: Zotero.Attachments.getTotalFileSize(),
			baseName: Zotero.Attachments.getFileBaseNameFromItem(%d),
			contentTypeFromFile: Zotero.Attachments.contentTypeFromFile(%q),
			importedIsPDF: imported.isPDFAttachment(),
			importedIsFile: imported.isFileAttachment(),
			importedIsStored: imported.isStoredFileAttachment()
		};
	})()`, pdf, itemID, pdf, itemID, pdf, collID, itemID, itemID, "book.epub")
	got := evalPromiseJSON(t, p, code)
	var out struct {
		Imported            int64   `json:"imported"`
		ImportedPath        string  `json:"importedPath"`
		Exists              bool    `json:"exists"`
		LinkMode            int     `json:"linkMode"`
		ContentType         string  `json:"contentType"`
		Linked              int64   `json:"linked"`
		LinkedMode          int     `json:"linkedMode"`
		LinkedPath          string  `json:"linkedPath"`
		Standalone          int64   `json:"standalone"`
		StandaloneParent    int64   `json:"standaloneParent"`
		StandaloneColls     []int64 `json:"standaloneCollections"`
		Web                 int64   `json:"web"`
		WebMode             int     `json:"webMode"`
		IsWeb               bool    `json:"isWeb"`
		WebPath             any     `json:"webPath"`
		StorageDir          string  `json:"storageDir"`
		StorageKeyDir       string  `json:"storageKeyDir"`
		Total               int64   `json:"total"`
		BaseName            string  `json:"baseName"`
		ContentTypeFromFile string  `json:"contentTypeFromFile"`
		ImportedIsPDF       bool    `json:"importedIsPDF"`
		ImportedIsFile      bool    `json:"importedIsFile"`
		ImportedIsStored    bool    `json:"importedIsStored"`
	}
	if err := jsonUnmarshal(got, &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if out.Imported == 0 || !strings.Contains(out.ImportedPath, "attachment.pdf") || !out.Exists {
		t.Errorf("imported = %+v", out)
	}
	if out.LinkMode != 0 || out.ContentType != "application/pdf" || !out.ImportedIsPDF || !out.ImportedIsFile || !out.ImportedIsStored {
		t.Errorf("imported flags = %+v", out)
	}
	if out.Linked == 0 || out.LinkedMode != 2 || !strings.Contains(out.LinkedPath, "attachment.pdf") {
		t.Errorf("linked = %+v", out)
	}
	if out.Standalone == 0 || out.StandaloneParent != 0 || len(out.StandaloneColls) != 1 || out.StandaloneColls[0] != collID {
		t.Errorf("standalone = %+v", out)
	}
	if out.Web == 0 || out.WebMode != 3 || !out.IsWeb || out.WebPath != false {
		t.Errorf("web = %+v", out)
	}
	if out.StorageDir == "" || out.StorageKeyDir == "" || out.Total <= 0 {
		t.Errorf("storage = %+v", out)
	}
	if out.BaseName == "" || out.ContentTypeFromFile != "application/epub+zip" {
		t.Errorf("names = %+v", out)
	}
	rec, ok := NewStoreLibrary(st, 1).ItemRecord(out.Imported)
	if !ok || rec.ParentID != itemID || rec.ItemType != "attachment" {
		t.Errorf("imported record = %+v", rec)
	}
	if _, ok := NewStoreLibrary(st, 1).ItemRecord(out.Web); !ok {
		t.Errorf("web attachment %d missing", out.Web)
	}
}

func TestDataRelations(t *testing.T) {
	st := openTestStore(t)
	first := addItem(t, st, 1, "RELX0001", "book", "First")
	second := addItem(t, st, 1, "RELX0002", "book", "Second")
	third := addItem(t, st, 1, "RELX0003", "book", "Third")
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	code := fmt.Sprintf(`
		var first = Zotero.Items.get(%d);
		var second = Zotero.Items.get(%d);
		var third = Zotero.Items.get(%d);
		var secondURI = Zotero.URI.getItemURI(second);
		first.addRelation(Zotero.Relations.replacedItemPredicate, secondURI);
		Zotero.Relations.copyObjectSubjectRelations(second, third);
		JSON.stringify({
			predicate: Zotero.Relations.replacedItemPredicate,
			related: Zotero.Relations.getByPredicateAndObject("item", "dc:replaces", secondURI).map(function (i) { return i.id; }),
			byObject: Zotero.Relations.getByObject("item", Zotero.URI.getItemURI(third)).map(function (r) { return r.predicate; }),
			firstRelations: first.getRelations()["dc:replaces"],
			reloaded: Zotero.Items.get(%d).getRelationsByPredicate("dc:replaces")
		})`, first, second, third, first)
	got := evalString(t, p, code)
	var out struct {
		Predicate      string   `json:"predicate"`
		Related        []int64  `json:"related"`
		ByObject       []string `json:"byObject"`
		FirstRelations []string `json:"firstRelations"`
		Reloaded       []string `json:"reloaded"`
	}
	if err := jsonUnmarshal(got, &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if out.Predicate != "dc:replaces" {
		t.Errorf("predicate = %q", out.Predicate)
	}
	if len(out.Related) != 1 || out.Related[0] != first {
		t.Errorf("related = %v, want [%d]", out.Related, first)
	}
	if len(out.ByObject) != 1 || out.ByObject[0] != "dc:replaces" {
		t.Errorf("byObject = %v", out.ByObject)
	}
	if len(out.Reloaded) != 2 {
		t.Errorf("reloaded = %v", out.Reloaded)
	}
	rec, ok := NewStoreLibrary(st, 1).ItemRecord(first)
	if !ok {
		t.Fatalf("first item missing")
	}
	if rel := rec.Relations["dc:replaces"]; len(rel) != 2 || !strings.HasSuffix(rel[1], thirdKey(t, st, third)) {
		t.Errorf("first relations = %v", rec.Relations)
	}
}

func thirdKey(t *testing.T, st *store.Store, id int64) string {
	t.Helper()
	key, err := st.ItemKey(id)
	if err != nil {
		t.Fatalf("item key: %v", err)
	}
	return key
}

func TestDataTypesAndFields(t *testing.T) {
	st := openTestStore(t)
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	code := `JSON.stringify({
		bookID: Zotero.ItemTypes.getID("book"),
		bookName: Zotero.ItemTypes.getName(Zotero.ItemTypes.getID("book")),
		bookLocalized: Zotero.ItemTypes.getLocalizedString(Zotero.ItemTypes.getID("book")),
		types: Zotero.ItemTypes.getTypes().length,
		missingType: Zotero.ItemTypes.getID("noSuchType"),
		titleID: Zotero.ItemFields.getID("title"),
		titleName: Zotero.ItemFields.getName(Zotero.ItemFields.getID("title")),
		titleLocalized: Zotero.ItemFields.getLocalizedString("title"),
		fields: Zotero.ItemFields.getAll().length,
		titleValidBook: Zotero.ItemFields.isValidForType(Zotero.ItemFields.getID("title"), Zotero.ItemTypes.getID("book")),
		titleValidCase: Zotero.ItemFields.isValidForType(Zotero.ItemFields.getID("title"), Zotero.ItemTypes.getID("case")),
		caseTitleField: Zotero.ItemFields.getName(Zotero.ItemFields.getFieldIDFromTypeAndBase(Zotero.ItemTypes.getID("case"), "title")),
		caseBase: Zotero.ItemFields.getName(Zotero.ItemFields.getBaseIDFromTypeAndField(Zotero.ItemTypes.getID("case"), Zotero.ItemFields.getID("caseName"))),
		titleFields: Zotero.ItemFields.getTypeFieldsFromBase("title").length,
		authorID: Zotero.CreatorTypes.getID("author"),
		authorName: Zotero.CreatorTypes.getName(Zotero.CreatorTypes.getID("author")),
		authorLocalized: Zotero.CreatorTypes.getLocalizedString("author"),
		bookCreators: Zotero.CreatorTypes.getTypesForItemType(Zotero.ItemTypes.getID("book")).length,
		bookPrimary: Zotero.CreatorTypes.getName(Zotero.CreatorTypes.getPrimaryIDForType(Zotero.ItemTypes.getID("book"))),
		authorValidBook: Zotero.CreatorTypes.isValidForItemType(Zotero.CreatorTypes.getID("author"), Zotero.ItemTypes.getID("book"))
	})`
	var out map[string]any
	got := evalString(t, p, code)
	if err := jsonUnmarshal(got, &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if out["bookName"] != "book" || out["bookLocalized"] == "" || out["bookLocalized"] == "book" {
		t.Errorf("item types = %v", out)
	}
	if out["missingType"] != false {
		t.Errorf("missing type = %v", out["missingType"])
	}
	if out["titleName"] != "title" || out["titleLocalized"] == "" {
		t.Errorf("title field = %v", out)
	}
	if out["titleValidBook"] != true || out["titleValidCase"] != false {
		t.Errorf("validity = %v", out)
	}
	if out["caseTitleField"] != "caseName" || out["caseBase"] != "title" {
		t.Errorf("base mapping = %v / %v", out["caseTitleField"], out["caseBase"])
	}
	if out["authorName"] != "author" || out["authorLocalized"] == "" {
		t.Errorf("creator type = %v", out)
	}
	if out["bookPrimary"] != "author" || out["authorValidBook"] != true {
		t.Errorf("primary creator = %v", out)
	}
}

func TestDataSearch(t *testing.T) {
	st := openTestStore(t)
	article := addItem(t, st, 1, "SRCH0001", "journalArticle", "Alpha Particles")
	book := addItem(t, st, 1, "SRCH0002", "book", "Beta Book")
	gone := addItem(t, st, 1, "SRCH0003", "book", "Trashed Book")
	if err := st.SetField(article, "DOI", "10.1/alpha"); err != nil {
		t.Fatalf("doi: %v", err)
	}
	if err := st.SetTags(article, []string{"physics"}); err != nil {
		t.Fatalf("tags: %v", err)
	}
	collID, err := st.CreateCollectionIn(1, "Papers", 0)
	if err != nil {
		t.Fatalf("collection: %v", err)
	}
	if _, err := st.AddToCollection(collID, []int64{book}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if err := st.TrashItems([]int64{gone}); err != nil {
		t.Fatalf("trash: %v", err)
	}
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	code := fmt.Sprintf(`(async function () {
		function run(conditions) {
			var s = new Zotero.Search({libraryID: 1});
			conditions.forEach(function (c) { s.addCondition(c[0], c[1], c[2]); });
			return s.search();
		}
		var results = {
			itemType: await run([["itemType", "is", "journalArticle"]]),
			tag: await run([["tag", "is", "physics"]]),
			title: await run([["title", "contains", "Alpha"]]),
			doi: await run([["DOI", "is", "10.1/alpha"]]),
			collection: await run([["collection", "is", "%d"]]),
			alive: await run([["deleted", "false", ""]]),
			deleted: await run([["deleted", "true", ""]]),
			topLevel: await run([["parent", "true", ""]])
		};
		return results;
	})()`, collID)
	got := evalPromiseJSON(t, p, code)
	var out struct {
		ItemType   []int64 `json:"itemType"`
		Tag        []int64 `json:"tag"`
		Title      []int64 `json:"title"`
		DOI        []int64 `json:"doi"`
		Collection []int64 `json:"collection"`
		Alive      []int64 `json:"alive"`
		Deleted    []int64 `json:"deleted"`
		TopLevel   []int64 `json:"topLevel"`
	}
	if err := jsonUnmarshal(got, &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	same := func(name string, list []int64, want ...int64) {
		t.Helper()
		if len(list) != len(want) {
			t.Errorf("%s = %v, want %v", name, list, want)
			return
		}
		for i := range want {
			if list[i] != want[i] {
				t.Errorf("%s = %v, want %v", name, list, want)
				return
			}
		}
	}
	same("itemType", out.ItemType, article)
	same("tag", out.Tag, article)
	same("title", out.Title, article)
	same("DOI", out.DOI, article)
	same("collection", out.Collection, book)
	same("alive", out.Alive, article, book)
	same("deleted", out.Deleted, gone)
	same("topLevel", out.TopLevel, article, book, gone)
}

func TestDataTags(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "TAGX0001", "book", "Tagged")
	if err := st.SetTags(id, []string{"old"}); err != nil {
		t.Fatalf("tags: %v", err)
	}
	if err := st.SetTagColor("old", "#FF6666", 0); err != nil {
		t.Fatalf("tag color: %v", err)
	}
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	code := `JSON.stringify({
		all: Zotero.Tags.getAll(1),
		color: Zotero.Tags.getColor("old"),
		missingColor: Zotero.Tags.getColor("nope")
	})`
	var out struct {
		All          []string `json:"all"`
		Color        string   `json:"color"`
		MissingColor any      `json:"missingColor"`
	}
	got := evalString(t, p, code)
	if err := jsonUnmarshal(got, &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if len(out.All) != 1 || out.All[0] != "old" || out.Color != "#FF6666" || out.MissingColor != false {
		t.Fatalf("tags = %+v", out)
	}
	evalString(t, p, `Zotero.Tags.rename("old", "new", 1); "ok"`)
	rec, ok := NewStoreLibrary(st, 1).ItemRecord(id)
	if !ok || !dataContainsString(rec.Tags, "new") || dataContainsString(rec.Tags, "old") {
		t.Errorf("tags after rename = %+v", rec.Tags)
	}
	evalString(t, p, `Zotero.Tags.removeFromLibrary("new", 1); "ok"`)
	rec, _ = NewStoreLibrary(st, 1).ItemRecord(id)
	if len(rec.Tags) != 0 {
		t.Errorf("tags after remove = %v", rec.Tags)
	}
}

type hookLibrary struct {
	*StoreLibrary
	writes int
}

func (h *hookLibrary) NotifyWritten() {
	h.writes++
}

func TestDataWriteHook(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "HOOK0001", "book", "Hook")
	collID, err := st.CreateCollectionIn(1, "Hook", 0)
	if err != nil {
		t.Fatalf("collection: %v", err)
	}
	lib := &hookLibrary{StoreLibrary: NewStoreLibrary(st, 1)}
	p := openDataPlugin(t, lib)
	code := fmt.Sprintf(`
		var item = new Zotero.Item("book");
		item.libraryID = 1;
		item.setField("title", "Hook Created");
		item.saveTx();
		Zotero.Items.get(%d).setCreators([{firstName: "A", lastName: "B"}]);
		Zotero.Items.get(%d).addToCollection(%d);
		Zotero.Collections.get(%d).addItem(%d);
		"ok"`, id, id, collID, collID, id)
	if got := evalString(t, p, code); got != "ok" {
		t.Fatalf("hook code = %q", got)
	}
	if lib.writes == 0 {
		t.Error("NotifyWritten was never called")
	}
}

func TestDataWithoutLibraryData(t *testing.T) {
	mem := newMemLibrary(&ItemData{
		ID:        1,
		Key:       "MEMO0001",
		LibraryID: 1,
		ItemType:  "book",
		Fields:    map[string]string{"title": "Mem"},
		Tags:      []string{"memtag"},
	})
	p := openDataPlugin(t, mem)
	code := `JSON.stringify({
		creators: Zotero.Items.get(1).getCreators(),
		collections: Zotero.Items.get(1).getCollections(),
		attachments: Zotero.Items.get(1).getAttachments(),
		notes: Zotero.Items.get(1).getNotes(),
		relations: Zotero.Items.get(1).getRelations(),
		best: Zotero.Items.get(1).getBestAttachment(),
		userLib: Zotero.Libraries.userLibraryID,
		collectionGet: Zotero.Collections.get(1),
		collectionAll: Zotero.Collections.getByLibrary(1),
		tags: Zotero.Tags.getAll(1),
		newID: (function () { var item = new Zotero.Item("book"); item.saveTx(); return item.id; })(),
		byKey: Zotero.Items.getByLibraryAndKey(1, "MEMO0001")
	})`
	var out map[string]any
	got := evalString(t, p, code)
	if err := jsonUnmarshal(got, &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	for _, key := range []string{"creators", "collections", "attachments", "notes"} {
		list, ok := out[key].([]any)
		if !ok || len(list) != 0 {
			t.Errorf("%s = %v, want []", key, out[key])
		}
	}
	if out["best"] != false || out["collectionGet"] != false || out["byKey"] != false {
		t.Errorf("fallbacks = %v", out)
	}
	if out["userLib"] != float64(1) {
		t.Errorf("userLibraryID = %v", out["userLib"])
	}
	if list, ok := out["collectionAll"].([]any); !ok || len(list) != 0 {
		t.Errorf("collections = %v", out["collectionAll"])
	}
	if list, ok := out["tags"].([]any); !ok || len(list) != 0 {
		t.Errorf("tags = %v", out["tags"])
	}
	if list, ok := out["relations"].(map[string]any); !ok || len(list) != 0 {
		t.Errorf("relations = %v", out["relations"])
	}
	if out["newID"] != float64(0) {
		t.Errorf("newID = %v, want 0", out["newID"])
	}
	if got := evalPromiseJSON(t, p, `Zotero.Attachments.importFromFile({file: "/tmp/x.pdf"})`); got != "false" {
		t.Errorf("importFromFile = %s, want false", got)
	}
	if got := evalPromiseJSON(t, p, `Zotero.Search ? new Zotero.Search().search() : []`); got != "[]" {
		t.Errorf("search = %s, want []", got)
	}
	evalString(t, p, `var item = Zotero.Items.get(1); item.setField("title", "Mem Saved"); item.saveTx(); "ok"`)
	if len(mem.saved) == 0 {
		t.Error("memLibrary save not called")
	}
}

func TestDataZotmoovMissing(t *testing.T) {
	dir := os.Getenv("GOTERO_XPI_DIR")
	if dir == "" {
		t.Skip("GOTERO_XPI_DIR 未设置")
	}
	path := filepath.Join(dir, "zotmoov", "plugin.xpi")
	if _, err := os.Stat(path); err != nil {
		t.Skip("zotmoov 未下载")
	}
	st := openTestStore(t)
	addItem(t, st, 1, "ZMV00001", "book", "ZotMoov probe")
	p, err := Open(path, NewStoreLibrary(st, 1), filepath.Join(t.TempDir(), "prefs.json"))
	if err != nil {
		t.Fatalf("open zotmoov: %v", err)
	}
	t.Cleanup(p.Close)
	ctx, cancel := startupCtx(t)
	defer cancel()
	if err := p.Startup(ctx); err == nil {
		t.Logf("zotmoov started")
	}
	t.Logf("missing: %v", p.Missing())
	for _, name := range p.Missing() {
		if strings.Contains(name, "Attachments") || strings.Contains(name, "Relations") {
			t.Errorf("data api still missing: %s", name)
		}
	}
}

func TestDataBaseFieldMapping(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "BASE0001", "case", "")
	if err := st.SetField(id, "caseName", "Roe v. Wade"); err != nil {
		t.Fatalf("case name: %v", err)
	}
	if err := st.SetField(id, "court", "Supreme Court"); err != nil {
		t.Fatalf("court: %v", err)
	}
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	code := fmt.Sprintf(`JSON.stringify({
		type: Zotero.Items.get(%d).itemType,
		title: Zotero.Items.get(%d).getField("title"),
		titleBase: Zotero.Items.get(%d).getField("title", false, true),
		caseName: Zotero.Items.get(%d).getField("caseName"),
		display: Zotero.Items.get(%d).getDisplayTitle()
	})`, id, id, id, id, id)
	var out map[string]any
	got := evalString(t, p, code)
	if err := jsonUnmarshal(got, &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if out["title"] != "Roe v. Wade" || out["titleBase"] != "Roe v. Wade" || out["caseName"] != "Roe v. Wade" {
		t.Errorf("base mapping = %v", out)
	}
	if out["display"] != "Roe v. Wade" {
		t.Errorf("display = %v", out["display"])
	}
	set := fmt.Sprintf(`
		var item = Zotero.Items.get(%d);
		item.setField("title", "New Case Name");
		item.saveTx();
		JSON.stringify({title: Zotero.Items.get(%d).getField("title")})`, id, id)
	if got := evalString(t, p, set); got != `{"title":"New Case Name"}` {
		t.Errorf("setField title = %s", got)
	}
	raw, err := st.ItemData(id)
	if err != nil {
		t.Fatalf("item data: %v", err)
	}
	if got, _ := raw["caseName"].(string); got != "New Case Name" {
		t.Errorf("caseName = %q", got)
	}
	if _, ok := raw["title"]; ok {
		t.Errorf("title field leaked into case item")
	}
}

func TestDataMergeItemsModule(t *testing.T) {
	st := openTestStore(t)
	master := addItem(t, st, 1, "MERG0001", "journalArticle", "Master")
	other := addItem(t, st, 1, "MERG0002", "journalArticle", "Duplicate")
	noteID, err := st.NewNote(other, 0)
	if err != nil {
		t.Fatalf("note: %v", err)
	}

	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	got := evalPromiseJSON(t, p, fmt.Sprintf(`(function () {
		var mod = ChromeUtils.importESModule("chrome://zotero/content/mergeItems.mjs");
		var item = Zotero.Items.get(%d);
		item.setField("DOI", "10.5555/merged");
		return mod.mergeItems(item, [Zotero.Items.get(%d)]);
	})()`, master, other))
	if strings.Contains(got, "error") {
		t.Fatalf("mergeItems = %s\nmissing: %v", got, p.Missing())
	}
	for _, m := range p.Missing() {
		if strings.Contains(m, "mergeItems") {
			t.Fatalf("mergeItems still reported missing: %v", p.Missing())
		}
	}
	if r, err := st.Query(`SELECT deleted FROM items WHERE id=?`, other); err != nil || !r.Next() || r.Int("deleted") != 1 {
		t.Errorf("duplicate %d not trashed", other)
	}
	rec, ok := NewStoreLibrary(st, 1).ItemRecord(noteID)
	if !ok || rec.ParentID != master {
		t.Errorf("note parent = %+v, want %d", rec, master)
	}
	d, ok := NewStoreLibrary(st, 1).Item(master)
	if !ok || d.Fields["DOI"] != "10.5555/merged" {
		t.Errorf("master DOI = %+v", d)
	}
}
