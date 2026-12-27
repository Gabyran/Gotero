package store

import (
	"context"
	"sort"
	"testing"
	"time"

	"gotero/internal/sync"
)

func findFixture(t *testing.T) (*Store, map[string]int64) {
	t.Helper()
	st := openTestStore(t)
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, userLib, typ, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put(sync.TypeCollection, "COLLPOES", map[string]any{"name": "Poesía"})
	put(sync.TypeCollection, "COLLGAMO", map[string]any{"name": "Elguera", "parentCollection": "COLLPOES"})
	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	put(sync.TypeItem, "ITEMAAAA", map[string]any{
		"itemType": "book", "title": "El jardín de las águilas", "date": "1992",
		"creators":    []any{map[string]any{"creatorType": "author", "lastName": "Elguera", "firstName": "Tomás"}},
		"tags":        []any{map[string]any{"tag": "poesía"}, map[string]any{"tag": "invierno", "type": 1}},
		"collections": []any{"COLLPOES"}, "dateAdded": now, "dateModified": now,
	})
	put(sync.TypeItem, "ATTAAAAA", map[string]any{"itemType": "attachment", "parentItem": "ITEMAAAA", "title": "Full Text PDF",
		"linkMode": "imported_file", "contentType": "application/pdf", "filename": "a.pdf"})
	put(sync.TypeItem, "NOTEAAAA", map[string]any{"itemType": "note", "parentItem": "ITEMAAAA", "note": "<p>Sobre la nieve 雪</p>"})
	put(sync.TypeItem, "ANNAAAAA", map[string]any{"itemType": "annotation", "parentItem": "ATTAAAAA", "annotationType": "highlight",
		"annotationText": "el silencio blanco", "annotationComment": "重要的段落", "annotationColor": "#ffd400"})
	put(sync.TypeItem, "ITEMBBBB", map[string]any{
		"itemType": "journalArticle", "title": "La sombra del relojero", "date": "1914-03-02", "publicationTitle": "Revista de la Bruma",
		"creators":    []any{map[string]any{"creatorType": "author", "lastName": "Queralt", "firstName": "Nuria"}},
		"tags":        []any{map[string]any{"tag": "novela"}},
		"collections": []any{"COLLGAMO"}, "dateAdded": "2020-01-01 00:00:00", "dateModified": "2020-01-01 00:00:00",
	})
	put(sync.TypeItem, "NOTEBBBB", map[string]any{"itemType": "note", "parentItem": "ITEMBBBB", "note": "<p>nota sin relación</p>"})
	put(sync.TypeItem, "ITEMCCCC", map[string]any{
		"itemType": "book", "title": "La casa de los espejos", "date": "1968", "extra": "boom latinoamericano",
		"creators":  []any{map[string]any{"creatorType": "author", "lastName": "Berrío", "firstName": "Iván"}},
		"tags":      []any{map[string]any{"tag": "novela"}},
		"dateAdded": "2019-05-05 00:00:00", "dateModified": "2019-05-05 00:00:00",
	})
	put(sync.TypeItem, "ITEMDDDD", map[string]any{"itemType": "book", "title": "Borrado de Elguera", "deleted": true,
		"dateAdded": "2019-05-05 00:00:00", "dateModified": "2019-05-05 00:00:00"})
	ids := map[string]int64{}
	for _, k := range []string{"ITEMAAAA", "ATTAAAAA", "NOTEAAAA", "ANNAAAAA", "ITEMBBBB", "NOTEBBBB", "ITEMCCCC", "ITEMDDDD"} {
		id, err := st.itemID(userLib, k)
		if err != nil || id == 0 {
			t.Fatalf("item %s: %v", k, err)
		}
		ids[k] = id
	}
	if err := st.SetItemFullText(ids["ATTAAAAA"], "实力文本\n摘 要：陆怀川在《雾港手记》中把现实与记忆交错。La lírica de Tomás Elguera es invernal."); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureFulltextIndex(); err != nil {
		t.Fatal(err)
	}
	return st, ids
}

func tops(t *testing.T, st *Store, conds []Condition, ids map[string]int64) []string {
	t.Helper()
	res, err := st.Find(conds, FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	names := map[int64]string{}
	for k, v := range ids {
		names[v] = k
	}
	var out []string
	for _, id := range res.Top {
		out = append(out, names[id])
	}
	sort.Strings(out)
	return out
}

func same(a []string, b ...string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestQuickSearchModes(t *testing.T) {
	st, ids := findFixture(t)
	cases := []struct {
		mode, q string
		want    []string
	}{
		{ModeTitleCreatorYear, "elguera", []string{"ITEMAAAA"}},
		{ModeTitleCreatorYear, "1914", []string{"ITEMBBBB"}},
		{ModeTitleCreatorYear, "bruma", []string{"ITEMBBBB"}},
		{ModeTitleCreatorYear, "berrio", []string{"ITEMCCCC"}},
		{ModeTitleCreatorYear, "AGUILAS elguera", []string{"ITEMAAAA"}},
		{ModeTitleCreatorYear, "elguera relojero", nil},
		{ModeTitleCreatorYear, "boom", nil},
		{ModeTitleCreatorYear, "nieve", nil},
		{ModeTitleCreatorYear, "full text", []string{"ITEMAAAA"}},
		{ModeFields, "boom", []string{"ITEMCCCC"}},
		{ModeFields, "novela", []string{"ITEMBBBB", "ITEMCCCC"}},
		{ModeFields, "nieve", []string{"ITEMAAAA"}},
		{ModeFields, "silencio", nil},
		{ModeEverything, "silencio", []string{"ITEMAAAA"}},
		{ModeEverything, "重要", []string{"ITEMAAAA"}},
		{ModeEverything, "陆怀川", []string{"ITEMAAAA"}},
		{ModeEverything, "摘要", []string{"ITEMAAAA"}},
		{ModeEverything, "雾", []string{"ITEMAAAA"}},
		{ModeEverything, "invernal", []string{"ITEMAAAA"}},
		{ModeEverything, "川怀陆", nil},
	}
	for _, c := range cases {
		got := tops(t, st, QuickConditions(c.mode, c.q), ids)
		if !same(got, c.want...) {
			t.Errorf("%s %q: got %v want %v", c.mode, c.q, got, c.want)
		}
	}
	res, err := st.Find(QuickConditions(ModeFields, "nieve"), FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Match[ids["NOTEAAAA"]] || res.Match[ids["ITEMAAAA"]] || res.Match[ids["ATTAAAAA"]] {
		t.Errorf("child note match: %v", res.Match)
	}
	res, _ = st.Find(QuickConditions(ModeEverything, "陆怀川"), FindOptions{})
	if !res.Match[ids["ATTAAAAA"]] || res.Match[ids["ITEMAAAA"]] {
		t.Errorf("fulltext match should mark the attachment only: %v", res.Match)
	}
	res, _ = st.Find(QuickConditions(ModeEverything, "silencio"), FindOptions{})
	if !res.Match[ids["ATTAAAAA"]] || res.Match[ids["ANNAAAAA"]] {
		t.Errorf("annotation match should map to its attachment: %v", res.Match)
	}
	if got := tops(t, st, QuickConditions(ModeTitleCreatorYear, "borrado"), ids); len(got) != 0 {
		t.Errorf("deleted item found: %v", got)
	}
	res, _ = st.Find(QuickConditions(ModeTitleCreatorYear, "borrado"), FindOptions{Deleted: true})
	if !res.Match[ids["ITEMDDDD"]] {
		t.Error("deleted item not found in trash scope")
	}
	if err := st.SetItemFullText(ids["ATTAAAAA"], "texto nuevo sobre la generación del 27"); err != nil {
		t.Fatal(err)
	}
	if got := tops(t, st, QuickConditions(ModeEverything, "generacion"), ids); !same(got, "ITEMAAAA") {
		t.Errorf("reindexed fulltext: %v", got)
	}
	if got := tops(t, st, QuickConditions(ModeEverything, "陆怀川"), ids); len(got) != 0 {
		t.Errorf("stale fulltext: %v", got)
	}
}

func TestAdvancedConditions(t *testing.T) {
	st, ids := findFixture(t)
	c := func(cond, op, val string) Condition { return Condition{Condition: cond, Operator: op, Value: val} }
	cases := []struct {
		name  string
		conds []Condition
		want  []string
	}{
		{"all", []Condition{c("tag", "is", "novela"), c("creator", "contains", "queralt")}, []string{"ITEMBBBB"}},
		{"any", []Condition{c("joinMode", "any", ""), c("title", "contains", "espejos"), c("creator", "contains", "queralt")}, []string{"ITEMBBBB", "ITEMCCCC"}},
		{"tag isNot", []Condition{c("itemType", "is", "book"), c("tag", "isNot", "novela"), c("noChildren", "true", "")}, []string{"ITEMAAAA"}},
		{"collection", []Condition{c("collection", "is", "COLLPOES")}, []string{"ITEMAAAA"}},
		{"collection recursive", []Condition{c("collection", "is", "COLLPOES"), c("recursive", "true", "")}, []string{"ITEMAAAA", "ITEMBBBB"}},
		{"date before", []Condition{c("date", "isBefore", "1950")}, []string{"ITEMBBBB"}},
		{"date after", []Condition{c("date", "isAfter", "1914"), c("noChildren", "true", "")}, []string{"ITEMAAAA", "ITEMCCCC"}},
		{"date is", []Condition{c("date", "is", "1914-03")}, []string{"ITEMBBBB"}},
		{"added last", []Condition{c("dateAdded", "isInTheLast", "7 days"), c("noChildren", "true", "")}, []string{"ITEMAAAA"}},
		{"creator not", []Condition{c("creator", "doesNotContain", "elguera"), c("noChildren", "true", "")}, []string{"ITEMBBBB", "ITEMCCCC"}},
		{"note", []Condition{c("note", "contains", "relación")}, []string{"ITEMBBBB"}},
		{"childNote", []Condition{c("childNote", "contains", "nieve")}, []string{"ITEMAAAA"}},
		{"fulltext", []Condition{c("fulltextContent", "contains", "雾港")}, []string{"ITEMAAAA"}},
		{"annotation", []Condition{c("annotationComment", "contains", "重要")}, []string{"ITEMAAAA"}},
		{"field", []Condition{c("extra", "contains", "boom")}, []string{"ITEMCCCC"}},
		{"publication", []Condition{c("publicationTitle", "is", "revista de la bruma")}, []string{"ITEMBBBB"}},
	}
	for _, cs := range cases {
		if got := tops(t, st, cs.conds, ids); !same(got, cs.want...) {
			t.Errorf("%s: got %v want %v", cs.name, got, cs.want)
		}
	}
	res, err := st.Find([]Condition{c("tag", "is", "poesía"), c("includeParentsAndChildren", "true", "")}, FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Match[ids["ITEMAAAA"]] || !res.Match[ids["ATTAAAAA"]] || !res.Match[ids["NOTEAAAA"]] {
		t.Errorf("includeParentsAndChildren: %v", res.Match)
	}
	res, _ = st.Find([]Condition{c("tag", "is", "poesía")}, FindOptions{})
	if res.Match[ids["NOTEAAAA"]] {
		t.Errorf("children matched without includeParentsAndChildren: %v", res.Match)
	}
	key, err := st.SaveSearch("", "Novelas", []Condition{c("tag", "is", "novela")})
	if err != nil {
		t.Fatal(err)
	}
	if got := tops(t, st, []Condition{c("savedSearch", "is", key), c("title", "contains", "relojero")}, ids); !same(got, "ITEMBBBB") {
		t.Errorf("savedSearch condition: %v", got)
	}
	if got := tops(t, st, []Condition{c("savedSearch", "isNot", key), c("itemType", "is", "book"), c("noChildren", "true", "")}, ids); !same(got, "ITEMAAAA") {
		t.Errorf("savedSearch isNot: %v", got)
	}
}

func TestSavedSearchPersists(t *testing.T) {
	st, ids := findFixture(t)
	ctx := context.Background()
	conds := []Condition{{"joinMode", "any", ""}, {"tag", "is", "novela"}, {"title", "contains", "águilas"}, {"noChildren", "true", ""}}
	key, err := st.SaveSearch("", "Mis novelas", conds)
	if err != nil {
		t.Fatal(err)
	}
	unsynced, _ := st.UnsyncedKeys(ctx, userLib, sync.TypeSearch)
	if len(unsynced) != 1 || unsynced[0] != key {
		t.Fatalf("unsynced searches %v", unsynced)
	}
	path := st.dir + "/gotero.db"
	st.Close()
	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	list, err := st2.SavedSearches()
	if err != nil || len(list) != 1 {
		t.Fatalf("saved searches %v %v", list, err)
	}
	if list[0].Name != "Mis novelas" || len(list[0].Conditions) != 4 || list[0].Conditions[2] != conds[2] {
		t.Fatalf("reloaded search %+v", list[0])
	}
	res, err := st2.Find(list[0].Conditions, FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Top) != 3 || !res.Match[ids["ITEMAAAA"]] || res.Match[ids["NOTEAAAA"]] {
		t.Fatalf("saved search results %v", res)
	}
	if err := st2.RenameSearch(key, "Novelas y poesía"); err != nil {
		t.Fatal(err)
	}
	ss, _ := st2.SavedSearchByKey(key)
	if ss.Name != "Novelas y poesía" || len(ss.Conditions) != 4 {
		t.Fatalf("renamed %+v", ss)
	}
	if err := st2.MarkSynced(ctx, userLib, sync.TypeSearch, key, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := st2.SaveSearch(key, "Novelas", ss.Conditions[1:2]); err != nil {
		t.Fatal(err)
	}
	obj, _, _ := st2.GetObject(ctx, userLib, sync.TypeSearch, key)
	if obj.Version != 7 || obj.Synced || obj.Data["name"] != "Novelas" {
		t.Fatalf("edited search object %+v", obj)
	}
	if err := st2.DeleteSavedSearch(key); err != nil {
		t.Fatal(err)
	}
	if ss, _ := st2.SavedSearchByKey(key); ss != nil {
		t.Fatal("search not deleted")
	}
	del, _ := st2.DeletedKeys(ctx, userLib, sync.TypeSearch)
	if len(del) != 1 || del[0] != key {
		t.Fatalf("deleted keys %v", del)
	}
}

func TestTagColorsAndToggle(t *testing.T) {
	st, ids := findFixture(t)
	ctx := context.Background()
	if err := st.SetTagColors([]TagColor{{"重要", "#FF6666"}, {"poesía", "#5FB236"}}); err != nil {
		t.Fatal(err)
	}
	colors, err := st.TagColors()
	if err != nil || len(colors) != 2 || colors[0].Name != "重要" || colors[1].Color != "#5FB236" {
		t.Fatalf("colors %v %v", colors, err)
	}
	added, err := st.ToggleTag([]int64{ids["ITEMAAAA"], ids["ITEMBBBB"]}, "重要")
	if err != nil || !added {
		t.Fatalf("toggle add %v %v", added, err)
	}
	tags, _ := st.ItemTags()
	got := map[int64]map[string]int{}
	for _, tg := range tags {
		if got[tg.Item] == nil {
			got[tg.Item] = map[string]int{}
		}
		got[tg.Item][tg.Name] = tg.Type
	}
	if _, ok := got[ids["ITEMAAAA"]]["重要"]; !ok {
		t.Fatalf("tag not added: %v", got)
	}
	if typ, ok := got[ids["ITEMAAAA"]]["invierno"]; !ok || typ != 1 {
		t.Fatalf("automatic tag lost: %v", got[ids["ITEMAAAA"]])
	}
	unsynced, _ := st.UnsyncedKeys(ctx, userLib, sync.TypeItem)
	if len(unsynced) != 2 {
		t.Fatalf("unsynced items %v", unsynced)
	}
	res, _ := st.Find([]Condition{{"tag", "is", "重要"}, {"tag", "is", "novela"}}, FindOptions{})
	if len(res.Top) != 1 || res.Top[0] != ids["ITEMBBBB"] {
		t.Fatalf("tag intersection %v", res.Top)
	}
	if _, err := st.ToggleTag([]int64{ids["ITEMCCCC"]}, "重要"); err != nil {
		t.Fatal(err)
	}
	added, err = st.ToggleTag([]int64{ids["ITEMAAAA"], ids["ITEMBBBB"], ids["ITEMCCCC"]}, "重要")
	if err != nil || added {
		t.Fatalf("toggle remove %v %v", added, err)
	}
	res, _ = st.Find([]Condition{{"tag", "is", "重要"}}, FindOptions{})
	if len(res.Top) != 0 {
		t.Fatalf("tag still present on %v", res.Top)
	}
}

func z11FindFixture(t *testing.T) (*Store, map[string]int64) {
	t.Helper()
	st := openTestStore(t)
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, userLib, typ, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put(sync.TypeCollection, "COLLTHES", map[string]any{"name": "Thesis"})
	put(sync.TypeCollection, "COLLBIOP", map[string]any{"name": "Biophysics", "parentCollection": "COLLTHES"})

	put(sync.TypeItem, "ITEMCRSP", map[string]any{
		"itemType": "journalArticle", "title": "CRISPR-Cas9 Gene Editing in Neural Tissue",
		"date": "2021-04-12", "publicationTitle": "Science", "DOI": "10.1000/crispr.2021",
		"creators":    []any{map[string]any{"creatorType": "author", "firstName": "John", "lastName": "Smith"}},
		"tags":        []any{map[string]any{"tag": "to read"}, map[string]any{"tag": "foo"}, map[string]any{"tag": "biology"}},
		"collections": []any{"COLLBIOP"},
		"dateAdded":   "2024-03-15 10:00:00", "dateModified": "2024-03-16 10:00:00",
	})
	put(sync.TypeItem, "ATTCRSP1", map[string]any{
		"itemType": "attachment", "parentItem": "ITEMCRSP", "title": "CRISPR Supplement PDF",
		"linkMode": "imported_file", "contentType": "application/pdf", "filename": "crispr.pdf",
	})
	put(sync.TypeItem, "NOTECRS1", map[string]any{
		"itemType": "note", "parentItem": "ITEMCRSP", "note": "<p>Summary of neural editing results</p>",
	})
	put(sync.TypeItem, "ANNCRSP1", map[string]any{
		"itemType": "annotation", "parentItem": "ATTCRSP1", "annotationType": "highlight",
		"annotationText": "off-target rate", "annotationComment": "key metric", "annotationColor": "#ffd400",
	})

	put(sync.TypeItem, "ITEMDRFT", map[string]any{
		"itemType": "journalArticle", "title": "Neural Architecture Search Revisited",
		"date": "2022-08-01", "publicationTitle": "Nature Machine Intelligence",
		"creators":  []any{map[string]any{"creatorType": "author", "firstName": "Alice", "lastName": "Smith"}},
		"tags":      []any{map[string]any{"tag": "draft"}, map[string]any{"tag": "bar"}},
		"dateAdded": "2024-05-20 08:00:00", "dateModified": "2024-05-21 08:00:00",
	})
	put(sync.TypeItem, "NOTEDRF1", map[string]any{
		"itemType": "note", "parentItem": "ITEMDRFT", "note": "<p>Preliminary draft notes</p>",
	})

	put(sync.TypeItem, "ITEMBOOK", map[string]any{
		"itemType": "book", "title": "Deep Learning Foundations",
		"date": "1998", "ISBN": "978-0-262-03561-3", "extra": "archive note: archived copy",
		"creators":    []any{map[string]any{"creatorType": "author", "firstName": "Albert", "lastName": "Einstein"}},
		"tags":        []any{map[string]any{"tag": "classic"}},
		"collections": []any{"COLLTHES"},
		"dateAdded":   "2023-11-01 00:00:00", "dateModified": "2023-11-02 00:00:00",
	})

	put(sync.TypeItem, "ITEMOLD1", map[string]any{
		"itemType": "book", "title": "Relativity and Geometry", "date": "1975",
		"creators":  []any{map[string]any{"creatorType": "author", "firstName": "Albert", "lastName": "Einstein"}},
		"tags":      []any{map[string]any{"tag": "foo"}, map[string]any{"tag": "physics"}, map[string]any{"tag": "history"}, map[string]any{"tag": "relativity"}},
		"dateAdded": "2020-01-10 00:00:00", "dateModified": "2020-01-10 00:00:00",
	})
	put(sync.TypeItem, "NOTEOLD1", map[string]any{
		"itemType": "note", "parentItem": "ITEMOLD1", "note": "<p>spacetime tensor</p>",
	})
	put(sync.TypeItem, "NOTEOLD2", map[string]any{
		"itemType": "note", "parentItem": "ITEMOLD1", "note": "<p>second note</p>",
	})

	keys := []string{"ITEMCRSP", "ATTCRSP1", "NOTECRS1", "ANNCRSP1", "ITEMDRFT", "NOTEDRF1", "ITEMBOOK", "ITEMOLD1", "NOTEOLD1", "NOTEOLD2"}
	ids := make(map[string]int64, len(keys))
	for _, k := range keys {
		id, err := st.itemID(userLib, k)
		if err != nil || id == 0 {
			t.Fatalf("item %s: %v", k, err)
		}
		ids[k] = id
	}
	if err := st.SetItemFullText(ids["ATTCRSP1"], "cas9 guide rna cleavage efficiency"); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureFulltextIndex(); err != nil {
		t.Fatal(err)
	}
	return st, ids
}

func TestZ11QuickSearchSyntaxNaturalAndShortPrefix(t *testing.T) {
	st, ids := z11FindFixture(t)
	cases := []struct {
		name string
		mode string
		q    string
		want []string
	}{
		{"natural creator and tag disjunction", ModeTitleCreatorYear, "creator is smith and (tag is foo or bar)", []string{"ITEMCRSP", "ITEMDRFT"}},
		{"natural contains and not tag", ModeTitleCreatorYear, "title contains neural and not tag is draft", []string{"ITEMCRSP"}},
		{"natural added between", ModeTitleCreatorYear, "added between 2024-02 and 2024-06", []string{"ITEMCRSP", "ITEMDRFT"}},
		{"natural number of tags between", ModeTitleCreatorYear, "number of tags between 2 and 5", []string{"ITEMCRSP", "ITEMDRFT", "ITEMOLD1"}},
		{"natural number of notes gte", ModeTitleCreatorYear, "number of notes >= 2", []string{"ITEMOLD1"}},
		{"natural number of attachments gt", ModeTitleCreatorYear, "number of attachments > 0", []string{"ITEMCRSP"}},
		{"natural year gte", ModeTitleCreatorYear, "year >= 2021", []string{"ITEMCRSP", "ITEMDRFT"}},
		{"natural date after month", ModeTitleCreatorYear, "date after 2021-04", []string{"ITEMDRFT"}},
		{"natural item type", ModeTitleCreatorYear, "item type is journalArticle", []string{"ITEMCRSP", "ITEMDRFT"}},
		{"short prefix mixed with free text", ModeTitleCreatorYear, `crispr by:smith after:2020 tag:"to read" journal:science year:2021`, []string{"ITEMCRSP"}},
		{"short year range", ModeTitleCreatorYear, "year:1970-2000", []string{"ITEMBOOK", "ITEMOLD1"}},
		{"short before and author", ModeTitleCreatorYear, "before:2000 author:einstein", []string{"ITEMBOOK", "ITEMOLD1"}},
		{"short type title isbn collection", ModeTitleCreatorYear, `type:book title:"deep learning" isbn:978 collection:thesis`, []string{"ITEMBOOK"}},
		{"short doi", ModeTitleCreatorYear, "doi:10.1000", []string{"ITEMCRSP"}},
		{"short note in tcy mode", ModeTitleCreatorYear, "note:summary", []string{"ITEMCRSP"}},
		{"short has attachment", ModeTitleCreatorYear, "has:attachment", []string{"ITEMCRSP"}},
		{"short has pdf", ModeTitleCreatorYear, "has:pdf", []string{"ITEMCRSP"}},
		{"short tags count range and negated tag", ModeTitleCreatorYear, "tags:2-4 -tag:draft", []string{"ITEMCRSP", "ITEMOLD1"}},
		{"cross-mode explicit tag in tcy", ModeTitleCreatorYear, "tag:classic", []string{"ITEMBOOK"}},
		{"cross-mode plain tag still ignored in tcy", ModeTitleCreatorYear, "classic", nil},
		{"cross-mode free text obeys tcy", ModeTitleCreatorYear, "archived type:book", nil},
		{"cross-mode free text obeys fields", ModeFields, "archived type:book", []string{"ITEMBOOK"}},
		{"cross-mode free text obeys fields no fulltext", ModeFields, "cleavage by:smith", nil},
		{"cross-mode free text obeys everything with parent creator", ModeEverything, "cleavage by:smith", []string{"ITEMCRSP"}},
		{"plain text backward compatible", ModeTitleCreatorYear, "relativity and geometry", []string{"ITEMOLD1"}},
	}
	for _, tc := range cases {
		got := tops(t, st, QuickConditions(tc.mode, tc.q), ids)
		if !same(got, tc.want...) {
			t.Errorf("%s (%s %q): got %v, want %v", tc.name, tc.mode, tc.q, got, tc.want)
		}
	}
}

func TestZ11AllDateFieldsAndOriginalDate(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	put := func(key string, data map[string]any) int64 {
		t.Helper()
		data["key"] = key
		data["dateAdded"] = "2024-01-01 00:00:00"
		data["dateModified"] = "2024-01-01 00:00:00"
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
		id, err := st.itemID(userLib, key)
		if err != nil || id == 0 {
			t.Fatalf("item %s: %v", key, err)
		}
		return id
	}
	recentOrig := time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02")
	ids := map[string]int64{
		"ITEMPATN": put("ITEMPATN", map[string]any{
			"itemType": "patent", "title": "Quantum Sensor",
			"filingDate": "2021-04-10", "issueDate": "2023-09-01", "priorityDate": "2020-02-15",
		}),
		"ITEMORIG": put("ITEMORIG", map[string]any{
			"itemType": "book", "title": "Origin of Species Reprint",
			"date": "2009", "originalDate": "1859-11-24",
		}),
		"ITEMEXTR": put("ITEMEXTR", map[string]any{
			"itemType": "journalArticle", "title": "Electrodynamics Translation",
			"date": "2022", "extra": "Original Date: 1905-06-30\nPMID: 12345",
		}),
		"ITEMRECN": put("ITEMRECN", map[string]any{
			"itemType": "book", "title": "Recent Original Edition",
			"date": "2026", "extra": "Original Date: " + recentOrig,
		}),
	}
	c := func(cond, op, val string) Condition { return Condition{Condition: cond, Operator: op, Value: val} }
	cases := []struct {
		name  string
		conds []Condition
		want  []string
	}{
		{"filingDate is month", []Condition{c("filingDate", "is", "2021-04")}, []string{"ITEMPATN"}},
		{"filingDate isBefore", []Condition{c("filingDate", "isBefore", "2022")}, []string{"ITEMPATN"}},
		{"filingDate isAfter", []Condition{c("filingDate", "isAfter", "2020")}, []string{"ITEMPATN"}},
		{"issueDate is", []Condition{c("issueDate", "is", "2023-09")}, []string{"ITEMPATN"}},
		{"issueDate isAfter", []Condition{c("issueDate", "isAfter", "2023-08")}, []string{"ITEMPATN"}},
		{"issueDate isBefore", []Condition{c("issueDate", "isBefore", "2023-10")}, []string{"ITEMPATN"}},
		{"priorityDate is", []Condition{c("priorityDate", "is", "2020-02")}, []string{"ITEMPATN"}},
		{"originalDate isBefore hits schema and extra", []Condition{c("originalDate", "isBefore", "1910")}, []string{"ITEMEXTR", "ITEMORIG"}},
		{"originalDate is month from extra", []Condition{c("originalDate", "is", "1905-06")}, []string{"ITEMEXTR"}},
		{"originalDate isAfter", []Condition{c("originalDate", "isAfter", "1900")}, []string{"ITEMEXTR", "ITEMRECN"}},
		{"originalDate isNot", []Condition{c("originalDate", "isNot", "1859-11-24")}, []string{"ITEMEXTR", "ITEMPATN", "ITEMRECN"}},
		{"originalDate isInTheLast", []Condition{c("originalDate", "isInTheLast", "7 days")}, []string{"ITEMRECN"}},
	}
	for _, tc := range cases {
		if got := tops(t, st, tc.conds, ids); !same(got, tc.want...) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestZ11TitleCreatorYearItemKeyLookup(t *testing.T) {
	st, ids := findFixture(t)
	cases := []struct {
		q         string
		wantTop   []string
		wantMatch int64
	}{
		{"ATTAAAAA", []string{"ITEMAAAA"}, ids["ATTAAAAA"]},
		{"NOTEAAAA", []string{"ITEMAAAA"}, ids["NOTEAAAA"]},
		{"ANNAAAAA", []string{"ITEMAAAA"}, ids["ATTAAAAA"]},
		{"noteaaaa", []string{"ITEMAAAA"}, ids["NOTEAAAA"]},
		{"NOTEBBBB", []string{"ITEMBBBB"}, ids["NOTEBBBB"]},
	}
	for _, tc := range cases {
		res, err := st.Find(QuickConditions(ModeTitleCreatorYear, tc.q), FindOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if got := tops(t, st, QuickConditions(ModeTitleCreatorYear, tc.q), ids); !same(got, tc.wantTop...) {
			t.Errorf("key %q top: got %v, want %v", tc.q, got, tc.wantTop)
		}
		if !res.Match[tc.wantMatch] {
			t.Errorf("key %q expected match on %d, got %v", tc.q, tc.wantMatch, res.Match)
		}
	}
}

func TestZ11IsOperatorCaseAndDiacritics(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	put := func(key string, data map[string]any) int64 {
		t.Helper()
		data["key"] = key
		data["dateAdded"] = "2024-01-01 00:00:00"
		data["dateModified"] = "2024-01-01 00:00:00"
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
		id, err := st.itemID(userLib, key)
		if err != nil || id == 0 {
			t.Fatalf("item %s: %v", key, err)
		}
		return id
	}
	ids := map[string]int64{
		"ITEMDIAC": put("ITEMDIAC", map[string]any{
			"itemType": "journalArticle", "title": "Café",
			"publicationTitle": "Études Économiques",
			"creators":         []any{map[string]any{"creatorType": "author", "firstName": "Hans", "lastName": "Müller"}},
			"tags":             []any{map[string]any{"tag": "Übung"}},
		}),
		"ITEMPLAI": put("ITEMPLAI", map[string]any{
			"itemType": "journalArticle", "title": "Cafe Society",
			"publicationTitle": "Economic Studies",
			"creators":         []any{map[string]any{"creatorType": "author", "firstName": "Jane", "lastName": "Doe"}},
			"tags":             []any{map[string]any{"tag": "other"}},
		}),
	}
	c := func(cond, op, val string) Condition { return Condition{Condition: cond, Operator: op, Value: val} }
	cases := []struct {
		name  string
		conds []Condition
		want  []string
	}{
		{"title Café is cafe", []Condition{c("title", "is", "cafe")}, []string{"ITEMDIAC"}},
		{"title Café is CAFÉ", []Condition{c("title", "is", "CAFÉ")}, []string{"ITEMDIAC"}},
		{"creator Müller is muller", []Condition{c("creator", "is", "muller")}, []string{"ITEMDIAC"}},
		{"creator Müller is Müller", []Condition{c("creator", "is", "Müller")}, []string{"ITEMDIAC"}},
		{"creator Müller is HANS MULLER", []Condition{c("creator", "is", "HANS MULLER")}, []string{"ITEMDIAC"}},
		{"publication is etudes economiques", []Condition{c("publicationTitle", "is", "etudes economiques")}, []string{"ITEMDIAC"}},
		{"tag Übung is ubung", []Condition{c("tag", "is", "ubung")}, []string{"ITEMDIAC"}},
	}
	for _, tc := range cases {
		if got := tops(t, st, tc.conds, ids); !same(got, tc.want...) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestZ11NumericFieldComparisons(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	put := func(key string, data map[string]any) int64 {
		t.Helper()
		data["key"] = key
		data["dateAdded"] = "2024-01-01 00:00:00"
		data["dateModified"] = "2024-01-01 00:00:00"
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
		id, err := st.itemID(userLib, key)
		if err != nil || id == 0 {
			t.Fatalf("item %s: %v", key, err)
		}
		return id
	}
	ids := map[string]int64{
		"ITEMVOL3": put("ITEMVOL3", map[string]any{
			"itemType": "journalArticle", "title": "Volume Three Study",
			"volume": "3", "issue": "1", "pages": "12",
		}),
		"ITEMVOL5": put("ITEMVOL5", map[string]any{
			"itemType": "journalArticle", "title": "Volume Five Study",
			"volume": "5", "issue": "2", "pages": "45",
		}),
		"ITEMVOL6": put("ITEMVOL6", map[string]any{
			"itemType": "journalArticle", "title": "Volume Six Study",
			"volume": "6", "issue": "3", "pages": "88",
		}),
		"ITEMVL15": put("ITEMVL15", map[string]any{
			"itemType": "book", "title": "Volume Fifteen Monograph",
			"volume": "15", "numberOfVolumes": "20", "numPages": "320", "edition": "3",
		}),
	}
	cases := []struct {
		q    string
		want []string
	}{
		{"volume > 5", []string{"ITEMVL15", "ITEMVOL6"}},
		{"volume < 5", []string{"ITEMVOL3"}},
		{"volume >= 5", []string{"ITEMVL15", "ITEMVOL5", "ITEMVOL6"}},
		{"volume <= 5", []string{"ITEMVOL3", "ITEMVOL5"}},
		{"volume between 5 and 10", []string{"ITEMVOL5", "ITEMVOL6"}},
		{"issue >= 2 and pages < 60", []string{"ITEMVOL5"}},
		{"number of volumes >= 10 and numPages > 200 and edition >= 2", []string{"ITEMVL15"}},
	}
	for _, tc := range cases {
		got := tops(t, st, QuickConditions(ModeTitleCreatorYear, tc.q), ids)
		if !same(got, tc.want...) {
			t.Errorf("%q: got %v, want %v", tc.q, got, tc.want)
		}
	}
}
