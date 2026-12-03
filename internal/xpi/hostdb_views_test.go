package xpi

import (
	"fmt"
	"strings"
	"testing"

	"gotero/model"
)

func TestDBViewsAnswerRealPluginQueries(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "VIEW0001", "journalArticle", "Deep Learning Survey")
	if err := st.SetField(id, "DOI", "10.1000/abc"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetField(id, "date", "March 2020"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetCreators(id, []model.Creator{{First: "Ada", Last: "Lovelace", Role: "author"}}); err != nil {
		t.Fatal(err)
	}
	attID, err := st.AddAttachment(id, writeTestFile(t, "paper.pdf", "%PDF-1.4"), false)
	if err != nil {
		t.Fatal(err)
	}
	gone := addItem(t, st, 1, "VIEW0002", "journalArticle", "Deleted One")
	if err := st.SetField(gone, "DOI", "10.1000/abc"); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`UPDATE items SET deleted=1 WHERE id=?`, gone); err != nil {
		t.Fatal(err)
	}
	p := openDataPlugin(t, NewStoreLibrary(st, 1))

	byField := `Zotero.DB.columnQueryAsync("SELECT DISTINCT itemID FROM itemDataValues JOIN itemData USING (valueID) JOIN items USING (itemID) LEFT JOIN deletedItems USING (itemID) WHERE deletedItems.itemID IS NULL AND libraryID = ? AND itemTypeID = ? AND fieldID IN (?) AND (TRIM(UPPER(value)) LIKE ?)", [1, Zotero.ItemTypes.getID("journalArticle"), Zotero.ItemFields.getID("%s"), "%s"])`
	dbExpect(t, p, fmt.Sprintf(byField, "DOI", "%10.1000/ABC%"), fmt.Sprint(id))
	dbExpect(t, p, fmt.Sprintf(byField, "title", "%DEEP LEARNING%"), fmt.Sprint(id))

	byYear := `Zotero.DB.columnQueryAsync("SELECT DISTINCT itemID FROM itemDataValues JOIN itemData USING (valueID) JOIN items USING (itemID) WHERE fieldID IN (?) AND SUBSTR(value, 1, 4) >= ? AND SUBSTR(value, 1, 4) <= ?", [Zotero.ItemFields.getID("date"), "2019", "2021"])`
	dbExpect(t, p, byYear, fmt.Sprint(id))

	byCreator := `Zotero.DB.columnQueryAsync("SELECT DISTINCT itemID FROM itemCreators JOIN creators USING (creatorID) LEFT JOIN deletedItems USING (itemID) WHERE creatorTypeID = ? AND deletedItems.itemID IS NULL AND (TRIM(UPPER(firstName)) LIKE ? AND TRIM(UPPER(lastName)) LIKE ?) GROUP BY itemID HAVING COUNT(itemID) > 0", [Zotero.CreatorTypes.getID("author"), "ADA", "LOVELACE"])`
	dbExpect(t, p, byCreator, fmt.Sprint(id))

	rec, ok := NewStoreLibrary(st, 1).ItemRecord(attID)
	if !ok || rec == nil {
		t.Fatal("attachment record missing")
	}
	dbExpect(t, p, fmt.Sprintf(`Zotero.Items.getAsync(%d).then(function (a) { return Zotero.DB.queryAsync("SELECT 1 FROM itemAttachments WHERE PATH IS ? LIMIT 1", a.attachmentPath); }).then(function (r) { return r.length; })`, attID), "1")
	dbExpect(t, p, `Zotero.DB.columnQueryAsync("SELECT itemID FROM itemAttachments WHERE path LIKE ? ESCAPE '\\'", ["%paper.pdf"]).then(function (r) { return r.length; })`, "1")
	dbExpect(t, p, `Zotero.DB.tableExists("itemAttachments")`, "true")
}

func TestDBViewsCannotWriteLibrary(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "VIEW0003", "book", "Keep Me")
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	r := dbTry(t, p, fmt.Sprintf(`Zotero.DB.queryAsync("DELETE FROM items WHERE itemID=%d")`, id))
	if r.ok || !strings.Contains(r.err, "no such table") {
		t.Fatalf("写视图应报错，得到 ok=%v err=%q", r.ok, r.err)
	}
	q, err := st.Query(`SELECT 1 AS x FROM items WHERE id=?`, id)
	if err != nil || !q.Next() {
		t.Fatal("条目被删了")
	}
}

func TestDBViewsKeepPluginTables(t *testing.T) {
	st := openTestStore(t)
	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	dbRun(t, p, `Zotero.DB.queryAsync("CREATE TABLE IF NOT EXISTS my_plugin(a INTEGER)")`)
	dbRun(t, p, `Zotero.DB.queryAsync("INSERT INTO my_plugin(a) VALUES(7)")`)
	dbExpect(t, p, `Zotero.DB.valueQueryAsync("SELECT a FROM my_plugin")`, "7")
}
