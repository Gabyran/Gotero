package store

import (
	"fmt"
	"sort"
	"strings"

	"gotero/internal/zschema"
	"gotero/model"
	"gotero/tokenize"
)

type Row struct {
	ID       int64
	Type     string
	Title    string
	Creators string
	Date     string
	Added    string
	Modified string
}

type Collection struct {
	ID     int64
	Name   string
	Parent int64
	Count  int
}

type Hit struct {
	ID       int64
	Title    string
	Creators string
	Snippet  string
}

type Child struct {
	ID      int64
	Type    string
	Title   string
	Subtype string
	Text    string
	File    string
}

type Detail struct {
	Row
	Key         string
	Fields      []model.Field
	Creators    []model.Creator
	Tags        []string
	Notes       []Child
	Attachments []Child
	Annotations []model.Annotation
	ParentTitle string
	Deleted     bool
}

const (
	CollAll        = 0
	CollTrash      = -1
	CollUnfiled    = -2
	CollDuplicates = -3
)

func (s *Store) ListCollections() ([]Collection, error) {
	return s.ListCollectionsIn(s.defaultLibrary())
}

func (s *Store) ListCollectionsIn(libID int64) ([]Collection, error) {
	r, err := s.Query(`SELECT c.id AS id, c.name AS name, c.parent AS parent, COALESCE(cnt.n, 0) AS n
		FROM collections c
		LEFT JOIN (
			SELECT ci.coll AS coll, count(*) AS n
			FROM collection_items ci
			JOIN items i ON i.id=ci.item
			WHERE i.deleted=0
			GROUP BY ci.coll
		) cnt ON cnt.coll=c.id
		WHERE c.library=?
		ORDER BY c.name COLLATE NOCASE`, libID)
	if err != nil {
		return nil, err
	}
	out := make([]Collection, 0, r.Len())
	for r.Next() {
		out = append(out, Collection{ID: r.Int("id"), Name: r.Str("name"), Parent: r.Int("parent"), Count: int(r.Int("n"))})
	}
	return out, nil
}

func (s *Store) Counts() (all, trash, unfiled int, err error) {
	r, err := s.Query(`SELECT
		(SELECT count(*) FROM items WHERE deleted=0 AND listable=1) AS a,
		(SELECT count(*) FROM items WHERE deleted=1 AND type<>'annotation' AND (parent=0 OR parent IN (SELECT id FROM items WHERE deleted=0))) AS b,
		(SELECT count(*) FROM items WHERE deleted=0 AND listable=1 AND parent=0
			AND NOT EXISTS (SELECT 1 FROM collection_items ci WHERE ci.item=items.id)) AS c`)
	if err != nil {
		return 0, 0, 0, err
	}
	if r.Next() {
		all, trash, unfiled = int(r.Int("a")), int(r.Int("b")), int(r.Int("c"))
	}
	return
}

var sortExpr = map[string]string{
	"title":            "i.title COLLATE NOCASE",
	"creators":         "i.creators_sort COLLATE NOCASE",
	"date":             "i.date",
	"added":            "i.added",
	"type":             "i.type",
	"dateAdded":        "i.added",
	"dateModified":     "i.modified",
	"notes":            "(SELECT count(*) FROM items c WHERE c.parent=i.id AND c.type='note' AND c.deleted=0)",
	"publicationTitle": fieldSortExpr("publicationTitle"),
	"publisher":        fieldSortExpr("publisher"),
	"language":         fieldSortExpr("language"),
	"ISBN":             fieldSortExpr("ISBN"),
	"DOI":              fieldSortExpr("DOI"),
}

var sortEmptyLast = map[string]bool{
	"publicationTitle": true,
	"publisher":        true,
	"language":         true,
	"ISBN":             true,
	"DOI":              true,
}

func fieldSortExpr(name string) string {
	return "ifnull((SELECT val FROM fields WHERE item=i.id AND name='" + name + "'), '')"
}

func sortOrder(sortBy string, desc bool) string {
	expr, ok := sortExpr[sortBy]
	if !ok {
		expr = sortExpr["title"]
	}
	dir := "ASC"
	if desc {
		dir = "DESC"
	}
	if sortEmptyLast[sortBy] {
		return "(" + expr + "='') " + dir + ", " + expr + " " + dir + ", i.id"
	}
	return expr + " " + dir + ", i.id"
}

func (s *Store) ListItems(coll int64, sortBy string, desc bool, limit int) ([]Row, error) {
	order := sortOrder(sortBy, desc)
	var q string
	var args []any
	switch coll {
	case CollAll:
		q = `SELECT i.id, i.type, i.title, i.creators_sort, i.date, i.added, i.modified FROM items i WHERE i.deleted=0 AND i.listable=1 ORDER BY ` + order
	case CollTrash:
		q = `SELECT i.id, i.type, i.title, i.creators_sort, i.date, i.added, i.modified FROM items i WHERE i.deleted=1 AND i.type<>'annotation' AND (i.parent=0 OR i.parent IN (SELECT id FROM items WHERE deleted=0)) ORDER BY ` + order
	case CollUnfiled:
		q = `SELECT i.id, i.type, i.title, i.creators_sort, i.date, i.added, i.modified FROM items i WHERE i.deleted=0 AND i.listable=1 AND i.parent=0 AND i.id NOT IN (SELECT item FROM collection_items) ORDER BY ` + order
	case CollDuplicates:
		groups, err := s.FindDuplicates(0)
		if err != nil {
			return nil, err
		}
		ids := make([]int64, 0, len(groups))
		for _, g := range groups {
			ids = append(ids, g...)
		}
		return s.rowsInOrder(ids)
	default:
		q = `SELECT i.id, i.type, i.title, i.creators_sort, i.date, i.added, i.modified FROM items i JOIN collection_items ci ON ci.item=i.id WHERE ci.coll=? AND i.deleted=0 ORDER BY ` + order
		args = []any{coll}
	}
	if limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", limit)
	}
	r, err := s.Query(q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, r.Len())
	for r.Next() {
		out = append(out, rowOf(r))
	}
	return out, nil
}

func (s *Store) ListItemsRecursive(coll int64, sortBy string, desc bool, limit int) ([]Row, error) {
	tree, err := s.CollectionTree(coll)
	if err != nil {
		return nil, err
	}
	q := `SELECT i.id, i.type, i.title, i.creators_sort, i.date, i.added, i.modified FROM items i
		JOIN collection_items ci ON ci.item=i.id
		WHERE ci.coll IN (` + joinIDs(tree) + `) AND i.deleted=0 GROUP BY i.id ORDER BY ` + sortOrder(sortBy, desc)
	if limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", limit)
	}
	r, err := s.Query(q)
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, r.Len())
	for r.Next() {
		out = append(out, rowOf(r))
	}
	return out, nil
}

func (s *Store) Detail(id int64) (*Detail, error) {
	r, err := s.Query(`SELECT i.id, i.type, i.title, i.creators_sort, i.date, i.key, i.parent, i.deleted FROM items i WHERE i.id=?`, id)
	if err != nil {
		return nil, err
	}
	if !r.Next() {
		return nil, fmt.Errorf("item %d not found", id)
	}
	d := &Detail{Row: Row{ID: r.Int("id"), Type: r.Str("type"), Title: r.Str("title"), Creators: r.Str("creators_sort"), Date: r.Str("date")}, Key: r.Str("key"), Deleted: r.Int("deleted") != 0}
	parent := r.Int("parent")

	fr, err := s.Query(`SELECT name, val FROM fields WHERE item=? ORDER BY rowid`, id)
	if err != nil {
		return nil, err
	}
	for fr.Next() {
		d.Fields = append(d.Fields, model.Field{Name: fr.Str("name"), Value: fr.Str("val")})
	}
	if sc, err := zschema.Load(); err == nil {
		rank := map[string]int{}
		for i, name := range sc.Fields(d.Type) {
			rank[name] = i
		}
		sort.SliceStable(d.Fields, func(i, j int) bool {
			ri, ok1 := rank[d.Fields[i].Name]
			rj, ok2 := rank[d.Fields[j].Name]
			if !ok1 {
				ri = 1 << 20
			}
			if !ok2 {
				rj = 1 << 20
			}
			return ri < rj
		})
	}

	cr, err := s.Query(`SELECT first, last, mode, role FROM creators WHERE item=? ORDER BY ord`, id)
	if err != nil {
		return nil, err
	}
	for cr.Next() {
		d.Creators = append(d.Creators, model.Creator{First: cr.Str("first"), Last: cr.Str("last"), Mode: int(cr.Int("mode")), Role: cr.Str("role")})
	}

	tr, err := s.Query(`SELECT name FROM tags WHERE item=? ORDER BY name COLLATE NOCASE`, id)
	if err != nil {
		return nil, err
	}
	for tr.Next() {
		d.Tags = append(d.Tags, tr.Str("name"))
	}

	nr, err := s.Query(`SELECT n.item, n.title, n.html FROM notes n JOIN items i ON i.id=n.item WHERE n.parent=? AND i.deleted=0 ORDER BY n.item`, id)
	if err != nil {
		return nil, err
	}
	for nr.Next() {
		d.Notes = append(d.Notes, Child{ID: nr.Int("item"), Type: "note", Title: nr.Str("title"), Text: preview(model.StripHTML(nr.Str("html")), 400)})
	}

	ar, err := s.Query(`SELECT a.item, a.content_type, i.title, ifnull(a.path,'') AS file FROM attachments a JOIN items i ON i.id=a.item WHERE a.parent=? AND i.deleted=0 ORDER BY a.item`, id)
	if err != nil {
		return nil, err
	}
	for ar.Next() {
		d.Attachments = append(d.Attachments, Child{ID: ar.Int("item"), Type: "attachment", Title: ar.Str("title"), Subtype: ar.Str("content_type"), File: ar.Str("file")})
	}

	anr, err := s.Query(`SELECT a.item, a.type, a.author, a.text, a.comment, a.color, a.page, a.sort, a.position, a.external
		FROM annotations a JOIN attachments at ON at.item=a.parent WHERE at.parent=? ORDER BY a.sort`, id)
	if err != nil {
		return nil, err
	}
	for anr.Next() {
		d.Annotations = append(d.Annotations, model.Annotation{
			ItemID: anr.Int("item"), Type: int(anr.Int("type")), Author: anr.Str("author"), Text: anr.Str("text"),
			Comment: anr.Str("comment"), Color: anr.Str("color"), Page: anr.Str("page"), Sort: anr.Str("sort"),
			Position: anr.Str("position"), External: int(anr.Int("external")),
		})
	}

	if parent != 0 {
		pr, err := s.Query(`SELECT title FROM items WHERE id=?`, parent)
		if err == nil && pr.Next() {
			d.ParentTitle = pr.Str("title")
		}
	}
	return d, nil
}

func (s *Store) Search(q string, limit int) ([]Hit, error) {
	expr, like := tokenize.Query(q)
	if like == "" && expr == "" {
		return nil, nil
	}
	var rows []Row
	if expr == "" {
		r, err := s.Query(`SELECT id, type, title, creators_sort, date FROM items WHERE deleted=0 AND (title LIKE ? OR creators_sort LIKE ?) LIMIT ?`, like, like, limit)
		if err != nil {
			return nil, err
		}
		for r.Next() {
			rows = append(rows, Row{ID: r.Int("id"), Type: r.Str("type"), Title: r.Str("title"), Creators: r.Str("creators_sort")})
		}
		return s.hydrate(rows, q)
	}
	r, err := s.Query(`SELECT i.id, i.type, i.title, i.creators_sort, i.date FROM search s JOIN items i ON i.id=s.rowid
		WHERE search MATCH ? ORDER BY bm25(search, 8.0, 4.0, 1.0) LIMIT ?`, expr, limit)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		rows = append(rows, Row{ID: r.Int("id"), Type: r.Str("type"), Title: r.Str("title"), Creators: r.Str("creators_sort")})
	}
	return s.hydrate(rows, q)
}

func (s *Store) hydrate(rows []Row, q string) ([]Hit, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	n := len(rows)
	if n > 8 {
		n = 8
	}
	ids := make([]string, 0, n)
	for _, r := range rows[:n] {
		ids = append(ids, fmt.Sprint(r.ID))
	}
	snips := map[int64]string{}
	br, err := s.Query(`SELECT item, text FROM bodies WHERE item IN (` + strings.Join(ids, ",") + `)`)
	if err == nil {
		terms := tokenize.Tokens(q)
		for br.Next() {
			snips[br.Int("item")] = snippet(br.Str("text"), terms, 80)
		}
	}
	out := make([]Hit, 0, len(rows))
	for _, r := range rows {
		out = append(out, Hit{ID: r.ID, Title: r.Title, Creators: r.Creators, Snippet: snips[r.ID]})
	}
	return out, nil
}

func snippet(text string, terms []string, width int) string {
	if text == "" || len(terms) == 0 {
		return ""
	}
	lower := strings.ToLower(text)
	best := -1
	for _, t := range terms {
		if i := strings.Index(lower, strings.ToLower(t)); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	rs := []rune(text)
	idx := len([]rune(text[:best]))
	start := idx - width/3
	if start < 0 {
		start = 0
	}
	end := start + width
	if end > len(rs) {
		end = len(rs)
	}
	out := strings.Join(strings.Fields(string(rs[start:end])), " ")
	if start > 0 {
		out = "…" + out
	}
	if end < len(rs) {
		out += "…"
	}
	return out
}

func preview(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n]) + "…"
}

func (s *Store) ListTags() ([]string, error) {
	r, err := s.Query(`SELECT name, count(*) c FROM tags GROUP BY name ORDER BY c DESC, name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	var out []string
	for r.Next() {
		out = append(out, r.Str("name"))
	}
	return out, nil
}

func (s *Store) AttachmentPath(item int64) (string, string, error) {
	r, err := s.Query(`SELECT path, content_type FROM attachments WHERE item=?`, item)
	if err != nil {
		return "", "", err
	}
	if !r.Next() {
		return "", "", fmt.Errorf("attachment %d not found", item)
	}
	return r.Str("path"), r.Str("content_type"), nil
}

func (s *Store) ItemsByTag(tag string, limit int) ([]Row, error) {
	q := `SELECT i.id, i.type, i.title, i.creators_sort, i.date, i.added, i.modified FROM items i JOIN tags t ON t.item=i.id
		WHERE t.name=? AND i.deleted=0 AND i.listable=1 ORDER BY i.title COLLATE NOCASE`
	if limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", limit)
	}
	r, err := s.Query(q, tag)
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, r.Len())
	for r.Next() {
		out = append(out, rowOf(r))
	}
	return out, nil
}

func rowOf(r *Rows) Row {
	return Row{ID: r.Int("id"), Type: r.Str("type"), Title: r.Str("title"), Creators: r.Str("creators_sort"),
		Date: r.Str("date"), Added: r.Str("added"), Modified: r.Str("modified")}
}

func (s *Store) ItemKey(id int64) (string, error) {
	r, err := s.Query(`SELECT key FROM items WHERE id=?`, id)
	if err != nil {
		return "", err
	}
	if !r.Next() {
		return "", fmt.Errorf("item %d not found", id)
	}
	return r.Str("key"), nil
}

func (s *Store) AttachmentFile(id int64) (string, error) {
	path, _, err := s.AttachmentPath(id)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(path, "storage:") {
		return path, nil
	}
	key, err := s.ItemKey(id)
	if err != nil {
		return "", err
	}
	return key + "/" + strings.TrimPrefix(path, "storage:"), nil
}

func (s *Store) FirstAttachment(item int64) (int64, error) {
	r, err := s.Query(`SELECT item FROM attachments WHERE parent=? ORDER BY CASE content_type WHEN 'application/pdf' THEN 0 WHEN 'application/caj' THEN 1 ELSE 2 END, item LIMIT 1`, item)
	if err != nil {
		return 0, err
	}
	if !r.Next() {
		return 0, nil
	}
	return r.Int("item"), nil
}

func (s *Store) Stats() (items, notes, annotations, attachments int, err error) {
	r, err := s.Query(`SELECT
		(SELECT count(*) FROM items WHERE type NOT IN ('annotation','attachment','note')) AS a,
		(SELECT count(*) FROM notes) AS b,
		(SELECT count(*) FROM annotations) AS c,
		(SELECT count(*) FROM attachments) AS d`)
	if err != nil {
		return
	}
	if r.Next() {
		items, notes, annotations, attachments = int(r.Int("a")), int(r.Int("b")), int(r.Int("c")), int(r.Int("d"))
	}
	return
}

func SortRows(rows []Row, key string, desc bool) {
	sort.SliceStable(rows, func(a, b int) bool {
		var x, y string
		switch key {
		case "creators":
			x, y = rows[a].Creators, rows[b].Creators
		case "date":
			x, y = rows[a].Date, rows[b].Date
		case "type":
			x, y = rows[a].Type, rows[b].Type
		default:
			x, y = rows[a].Title, rows[b].Title
		}
		x, y = strings.ToLower(x), strings.ToLower(y)
		if desc {
			return x > y
		}
		return x < y
	})
}

type ChildRow struct {
	ID          int64
	Parent      int64
	Note        bool
	Title       string
	ContentType string
	File        string
}

func (s *Store) ChildRows() ([]ChildRow, error) {
	r, err := s.Query(`SELECT a.item AS id, a.parent AS parent, 0 AS note, i.title AS title, ifnull(a.content_type,'') AS ct, ifnull(a.path,'') AS file
		FROM attachments a JOIN items i ON i.id=a.item WHERE a.parent<>0 AND i.deleted=0
		UNION ALL
		SELECT n.item, n.parent, 1, ifnull(n.title,''), '', '' FROM notes n JOIN items i ON i.id=n.item WHERE n.parent<>0 AND i.deleted=0
		ORDER BY parent, note, title COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	out := make([]ChildRow, 0, r.Len())
	for r.Next() {
		out = append(out, ChildRow{ID: r.Int("id"), Parent: r.Int("parent"), Note: r.Int("note") != 0, Title: r.Str("title"), ContentType: r.Str("ct"), File: r.Str("file")})
	}
	return out, nil
}

type CreatorRow struct {
	Item int64
	model.Creator
}

func (s *Store) AllCreators() ([]CreatorRow, error) {
	r, err := s.Query(`SELECT item, first, last, mode, role FROM creators ORDER BY item, ord`)
	if err != nil {
		return nil, err
	}
	out := make([]CreatorRow, 0, r.Len())
	for r.Next() {
		out = append(out, CreatorRow{Item: r.Int("item"), Creator: model.Creator{First: r.Str("first"), Last: r.Str("last"), Mode: int(r.Int("mode")), Role: r.Str("role")}})
	}
	return out, nil
}
