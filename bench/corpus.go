package main

import (
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

type Doc struct {
	ID       int64
	Key      string
	Type     string
	Title    string
	Creators string
	Date     string
	Text     string
	Added    string
	Modified string
	Colls    []int64
}

type Coll struct {
	ID     int64
	Parent int64
	Name   string
}

type Corpus struct {
	Docs  []Doc
	Colls []Coll
	Mem   map[int64][]int64
	Files map[int64]string
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

func stripHTML(s string) string {
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&#39;", "'")
	return tagRe.ReplaceAllString(s, " ")
}

func LoadCorpus(path string) (*Corpus, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=query_only(1)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	c := &Corpus{Mem: map[int64][]int64{}, Files: map[int64]string{}}

	typeName := map[int64]string{}
	rows, err := db.Query(`SELECT itemTypeID, typeName FROM itemTypesCombined`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var n string
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		typeName[id] = n
	}
	rows.Close()

	fieldName := map[int64]string{}
	rows, err = db.Query(`SELECT fieldID, fieldName FROM fieldsCombined`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var n string
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		fieldName[id] = n
	}
	rows.Close()

	deleted := map[int64]bool{}
	rows, err = db.Query(`SELECT itemID FROM deletedItems`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		deleted[id] = true
	}
	rows.Close()

	byID := map[int64]*Doc{}
	kids := map[int64][]int64{}

	rows, err = db.Query(`SELECT itemID, itemTypeID, libraryID, key, version, synced, dateAdded, dateModified FROM items ORDER BY itemID`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, typ, lib, ver, synced int64
		var key, added, modified string
		if err := rows.Scan(&id, &typ, &lib, &key, &ver, &synced, &added, &modified); err != nil {
			return nil, err
		}
		d := Doc{ID: id, Key: key, Type: typeName[typ], Added: added, Modified: modified}
		c.Docs = append(c.Docs, d)
	}
	rows.Close()
	for i := range c.Docs {
		byID[c.Docs[i].ID] = &c.Docs[i]
	}

	rows, err = db.Query(`SELECT d.itemID, f.fieldName, v.value FROM itemData d JOIN fieldsCombined f ON f.fieldID=d.fieldID JOIN itemDataValues v ON v.valueID=d.valueID`)
	if err != nil {
		return nil, err
	}
	fields := map[int64][]string{}
	for rows.Next() {
		var id int64
		var name, value string
		if err := rows.Scan(&id, &name, &value); err != nil {
			return nil, err
		}
		if d := byID[id]; d != nil {
			if name == "title" {
				d.Title = value
			} else if name == "date" {
				d.Date = value
			}
		}
		fields[id] = append(fields[id], value)
	}
	rows.Close()

	rows, err = db.Query(`SELECT ic.itemID, c.lastName, c.firstName, c.fieldMode, ct.creatorType FROM itemCreators ic JOIN creators c ON c.creatorID=ic.creatorID JOIN creatorTypes ct ON ct.creatorTypeID=ic.creatorTypeID ORDER BY ic.itemID, ic.orderIndex`)
	if err != nil {
		return nil, err
	}
	names := map[int64][]string{}
	for rows.Next() {
		var id, mode int64
		var last, first, role string
		if err := rows.Scan(&id, &last, &first, &mode, &role); err != nil {
			return nil, err
		}
		if mode == 1 || first == "" {
			names[id] = append(names[id], last)
		} else {
			names[id] = append(names[id], last+", "+first)
		}
	}
	rows.Close()

	rows, err = db.Query(`SELECT it.itemID, t.name FROM itemTags it JOIN tags t ON t.tagID=it.tagID ORDER BY it.itemID`)
	if err != nil {
		return nil, err
	}
	tags := map[int64][]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		tags[id] = append(tags[id], name)
	}
	rows.Close()

	rows, err = db.Query(`SELECT itemID, parentItemID, title, note FROM itemNotes`)
	if err != nil {
		return nil, err
	}
	noteText := map[int64][]string{}
	for rows.Next() {
		var id int64
		var parent sql.NullInt64
		var title, note string
		if err := rows.Scan(&id, &parent, &title, &note); err != nil {
			return nil, err
		}
		if d := byID[id]; d != nil && title != "" {
			d.Title = title
		}
		txt := stripHTML(note)
		if parent.Valid {
			kids[parent.Int64] = append(kids[parent.Int64], id)
			noteText[parent.Int64] = append(noteText[parent.Int64], txt)
		}
	}
	rows.Close()

	rows, err = db.Query(`SELECT a.itemID, a.parentItemID, a.text, a.comment, a.color, a.pageLabel, a.type FROM itemAnnotations a`)
	if err != nil {
		return nil, err
	}
	annText := map[int64][]string{}
	for rows.Next() {
		var id, parent int64
		var text, comment, color, page sql.NullString
		var typ int64
		if err := rows.Scan(&id, &parent, &text, &comment, &color, &page, &typ); err != nil {
			return nil, err
		}
		annText[parent] = append(annText[parent], text.String+" "+comment.String)
	}
	rows.Close()

	rows, err = db.Query(`SELECT a.itemID, a.parentItemID, a.contentType, a.path FROM itemAttachments a`)
	if err != nil {
		return nil, err
	}
	type att struct {
		id, parent int64
		ctype      string
		path       string
	}
	var atts []att
	for rows.Next() {
		var id int64
		var parent sql.NullInt64
		var ctype, path sql.NullString
		if err := rows.Scan(&id, &parent, &ctype, &path); err != nil {
			return nil, err
		}
		if parent.Valid {
			atts = append(atts, att{id, parent.Int64, ctype.String, path.String})
		}
	}
	rows.Close()

	rows, err = db.Query(`SELECT collectionID, collectionName, parentCollectionID FROM collections`)
	if err != nil {
		return nil, err
	}
	collName := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		var parent sql.NullInt64
		if err := rows.Scan(&id, &name, &parent); err != nil {
			return nil, err
		}
		pc := int64(0)
		if parent.Valid {
			pc = parent.Int64
		}
		c.Colls = append(c.Colls, Coll{ID: id, Parent: pc, Name: name})
		collName[id] = name
	}
	rows.Close()

	rows, err = db.Query(`SELECT collectionID, itemID FROM collectionItems`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var cid, iid int64
		if err := rows.Scan(&cid, &iid); err != nil {
			return nil, err
		}
		c.Mem[cid] = append(c.Mem[cid], iid)
	}
	rows.Close()
	for i := range c.Colls {
		sort.Slice(c.Mem[c.Colls[i].ID], func(a, b int) bool { return c.Mem[c.Colls[i].ID][a] < c.Mem[c.Colls[i].ID][b] })
	}

	for _, a := range atts {
		c.Files[a.parent] = a.path
		c.Files[-a.id] = a.path
	}

	for i := range c.Docs {
		d := &c.Docs[i]
		d.Creators = strings.Join(names[d.ID], "; ")
		parts := append([]string{}, fields[d.ID]...)
		parts = append(parts, tags[d.ID]...)
		parts = append(parts, noteText[d.ID]...)
		parts = append(parts, annText[d.ID]...)
		if d.Text == "" {
			d.Text = strings.Join(parts, " ")
		} else {
			d.Text += " " + strings.Join(parts, " ")
		}
		d.Text = strings.Join(strings.Fields(d.Text), " ")
	}
	for cid, ids := range c.Mem {
		for _, id := range ids {
			if d := byID[id]; d != nil {
				d.Colls = append(d.Colls, cid)
			}
		}
	}
	return c, nil
}

func (c *Corpus) Clone(mult int) *Corpus {
	if mult == 1 {
		return c
	}
	out := &Corpus{Mem: map[int64][]int64{}, Files: map[int64]string{}}
	maxID := int64(0)
	for _, d := range c.Docs {
		if d.ID > maxID {
			maxID = d.ID
		}
	}
	for round := 0; round < mult; round++ {
		shift := int64(round) * (maxID + 10)
		for _, d := range c.Docs {
			nd := d
			nd.ID = d.ID + shift
			nd.Key = fmt.Sprintf("%s%d", d.Key, round)
			nd.Text += fmt.Sprintf(" copy%d", round)
			out.Docs = append(out.Docs, nd)
		}
	}
	for _, cl := range c.Colls {
		out.Colls = append(out.Colls, cl)
	}
	for cid, ids := range c.Mem {
		for _, id := range ids {
			for round := 0; round < mult; round++ {
				out.Mem[cid] = append(out.Mem[cid], id+int64(round)*(maxID+10))
			}
		}
	}
	return out
}

func (c *Corpus) Queries(n int) []string {
	seed := uint64(12345)
	next := func(m int) int {
		seed = seed*6364136223846793005 + 1442695040888963407
		return int((seed >> 33) % uint64(m))
	}
	var qs []string
	var cjk []string
	for _, d := range c.Docs {
		if d.Title == "" || d.Type == "annotation" || d.Type == "attachment" || d.Type == "note" {
			continue
		}
		rs := []rune(d.Title)
		h := 0
		for _, r := range rs {
			if r >= 0x4e00 && r <= 0x9fff {
				h++
			}
		}
		if h >= 3 && len(rs) > 4 {
			cjk = append(cjk, string(rs[next(len(rs)-3):][:2+next(2)]))
		}
	}
	for len(qs) < n {
		d := c.Docs[next(len(c.Docs))]
		var q string
		switch next(3) {
		case 0:
			ws := strings.Fields(d.Title)
			if len(ws) == 0 {
				continue
			}
			w := ws[next(len(ws))]
			if len([]rune(w)) < 3 {
				continue
			}
			q = strings.Map(func(r rune) rune {
				if r == ',' || r == '.' || r == ':' || r == ';' || r == '"' || r == '(' || r == ')' {
					return -1
				}
				return r
			}, w)
		case 1:
			if len(cjk) == 0 {
				continue
			}
			q = cjk[next(len(cjk))]
		case 2:
			if len(strings.Fields(d.Creators)) == 0 {
				continue
			}
			q = strings.TrimSuffix(strings.Split(d.Creators, ";")[0], ",")
			if len([]rune(q)) < 3 {
				continue
			}
		}
		qs = append(qs, q)
	}
	return qs
}
