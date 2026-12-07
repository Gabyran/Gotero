//go:build mygo_v0_pending

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"gotero/internal/attachname"
	"gotero/internal/connector"
)

const tabSessionPref = "reader.tabs"

type tabSessionEntry struct {
	Key   string `json:"key"`
	Group string `json:"group,omitempty"`
}

type tabSessionGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Collapsed bool   `json:"collapsed,omitempty"`
}

type tabSession struct {
	Tabs   []tabSessionEntry `json:"tabs"`
	Cur    int               `json:"cur"`
	Groups []tabSessionGroup `json:"groups,omitempty"`
}

type tabMeta struct {
	id         int64
	key        string
	deleted    bool
	path       string
	attTitle   string
	ownerID    int64
	ownerType  string
	ownerTitle string
	ownerDate  string
	author     string
	creators   []connector.Creator
}

func (a *App) formatTabMetaTitle(m tabMeta) string {
	name := attachmentBaseName(m.path)
	if name == "." {
		name = ""
	}
	own := strings.TrimSpace(m.attTitle)
	mode := a.readerTabTitleMode()
	if mode == "filename" {
		if name != "" {
			return name
		}
		if own != "" {
			return own
		}
		return m.key
	}
	title := strings.TrimSpace(m.ownerTitle)
	if title == "" {
		title = own
	}
	if title == "" {
		title = name
	}
	creator := attachname.FirstCreator(m.ownerType, m.creators)
	year := attachname.Year(m.ownerDate)
	var parts []string
	if mode == "creatorYearTitle" {
		parts = []string{creator, year, title}
	} else {
		parts = []string{title, creator, year}
	}
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		if name != "" {
			return name
		}
		return m.key
	}
	return strings.Join(out, " - ")
}

func (a *App) loadTabMetas(where string, args ...any) ([]tabMeta, error) {
	if a.st == nil {
		return nil, nil
	}
	r, err := a.st.Query(`SELECT i.id AS id, i.key AS key, i.deleted AS deleted,
		COALESCE(att.path, '') AS path, i.title AS att_title, i.parent AS parent_id,
		CASE WHEN i.parent<>0 AND p.id IS NOT NULL THEN p.id ELSE i.id END AS owner_id,
		CASE WHEN i.parent<>0 AND p.id IS NOT NULL THEN p.type ELSE i.type END AS owner_type,
		CASE WHEN i.parent<>0 AND p.id IS NOT NULL THEN p.title ELSE i.title END AS owner_title,
		CASE WHEN i.parent<>0 AND p.id IS NOT NULL THEN COALESCE(NULLIF(pf.val,''), p.date) ELSE COALESCE(NULLIF(ifd.val,''), i.date) END AS owner_date,
		COALESCE(NULLIF(p.creators_sort,''), i.creators_sort) AS author
		FROM items i
		LEFT JOIN attachments att ON att.item=i.id
		LEFT JOIN items p ON p.id=i.parent
		LEFT JOIN fields pf ON pf.item=p.id AND pf.name='date'
		LEFT JOIN fields ifd ON ifd.item=i.id AND ifd.name='date'
		WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	out := make([]tabMeta, 0, r.Len())
	ownerIDs := make([]int64, 0, r.Len())
	seenOwner := make(map[int64]bool, r.Len())
	for r.Next() {
		ownerID := r.Int("owner_id")
		m := tabMeta{
			id:         r.Int("id"),
			key:        r.Str("key"),
			deleted:    r.Int("deleted") != 0,
			path:       r.Str("path"),
			attTitle:   r.Str("att_title"),
			ownerID:    ownerID,
			ownerType:  r.Str("owner_type"),
			ownerTitle: r.Str("owner_title"),
			ownerDate:  r.Str("owner_date"),
			author:     r.Str("author"),
		}
		out = append(out, m)
		if ownerID != 0 && !seenOwner[ownerID] {
			seenOwner[ownerID] = true
			ownerIDs = append(ownerIDs, ownerID)
		}
	}
	if len(ownerIDs) == 0 {
		return out, nil
	}
	creatorsByOwner := make(map[int64][]connector.Creator, len(ownerIDs))
	const chunk = 400
	for start := 0; start < len(ownerIDs); start += chunk {
		end := min(start+chunk, len(ownerIDs))
		var b strings.Builder
		for i, id := range ownerIDs[start:end] {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "%d", id)
		}
		cr, err := a.st.Query(`SELECT item, first, last, mode, role FROM creators WHERE item IN (` + b.String() + `) ORDER BY item, ord`)
		if err != nil {
			return out, nil
		}
		for cr.Next() {
			oid := cr.Int("item")
			c := connector.Creator{CreatorType: cr.Str("role")}
			if cr.Int("mode") == 1 {
				c.Name = cr.Str("last")
			} else {
				c.FirstName = cr.Str("first")
				c.LastName = cr.Str("last")
			}
			creatorsByOwner[oid] = append(creatorsByOwner[oid], c)
		}
	}
	for i := range out {
		out[i].creators = creatorsByOwner[out[i].ownerID]
	}
	return out, nil
}

func (a *App) tabMetaByIDs(ids []int64) map[int64]tabMeta {
	res := make(map[int64]tabMeta, len(ids))
	if a.st == nil || len(ids) == 0 {
		return res
	}
	const chunk = 400
	for start := 0; start < len(ids); start += chunk {
		end := min(start+chunk, len(ids))
		var b strings.Builder
		for i, id := range ids[start:end] {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "%d", id)
		}
		metas, err := a.loadTabMetas(`i.id IN (` + b.String() + `)`)
		if err != nil {
			continue
		}
		for _, m := range metas {
			res[m.id] = m
		}
	}
	return res
}

func (a *App) tabMetaByKeys(keys []string) map[string]tabMeta {
	res := make(map[string]tabMeta, len(keys))
	if a.st == nil || len(keys) == 0 {
		return res
	}
	const chunk = 400
	for start := 0; start < len(keys); start += chunk {
		end := min(start+chunk, len(keys))
		part := keys[start:end]
		var ph strings.Builder
		args := make([]any, 0, len(part))
		for i, k := range part {
			if i > 0 {
				ph.WriteByte(',')
			}
			ph.WriteByte('?')
			args = append(args, k)
		}
		metas, err := a.loadTabMetas(`i.key IN (`+ph.String()+`)`, args...)
		if err != nil {
			continue
		}
		for _, m := range metas {
			if _, exists := res[m.key]; !exists {
				res[m.key] = m
			}
		}
	}
	return res
}

func (a *App) tabMetaUsable(m tabMeta) bool {
	if m.id == 0 || m.deleted || m.path == "" {
		return false
	}
	var diskPath string
	if strings.HasPrefix(m.path, "storage:") {
		diskPath = a.st.StoragePath(m.key, strings.TrimPrefix(m.path, "storage:"))
	} else {
		p, err := a.st.AttachmentStoragePath(m.id)
		if err != nil {
			return false
		}
		diskPath = p
	}
	_, err := os.Stat(diskPath)
	return err == nil
}

func (a *App) saveTabSession() {
	if a.st == nil {
		return
	}
	ts := a.tabs()
	a.pruneTabGroups()
	s := tabSession{Cur: -1}
	for i, t := range ts.list {
		s.Tabs = append(s.Tabs, tabSessionEntry{Key: t.key, Group: t.group})
		if t == ts.cur {
			s.Cur = i
		}
	}
	for _, g := range ts.groups {
		s.Groups = append(s.Groups, tabSessionGroup{ID: g.ID, Name: g.Name, Color: g.Color, Collapsed: g.Collapsed})
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return
	}
	a.st.SetPref(tabSessionPref, string(raw))
}

func (a *App) itemIDByKeyAny(key string) int64 {
	if key == "" {
		return 0
	}
	libs, err := a.st.Libraries(context.Background())
	if err != nil {
		return 0
	}
	for _, lib := range libs {
		if id, err := a.st.ItemIDByKey(lib.ID, key); err == nil && id != 0 {
			return id
		}
	}
	return 0
}

func (a *App) attachmentUsable(id int64) bool {
	if id == 0 {
		return false
	}
	if gone, err := a.st.ItemDeleted(id); err != nil || gone {
		return false
	}
	path, err := a.st.AttachmentStoragePath(id)
	if err != nil {
		return false
	}
	if _, err := os.Stat(path); err != nil {
		return false
	}
	return true
}

func (a *App) restoreTabSession() {
	if a.st == nil {
		return
	}
	raw := a.st.Pref(tabSessionPref, "")
	if raw == "" {
		return
	}
	var s tabSession
	if json.Unmarshal([]byte(raw), &s) != nil {
		return
	}
	ts := a.tabs()
	ts.list = nil
	ts.cur = nil
	ts.groups = nil
	for _, g := range s.Groups {
		if g.ID == "" || strings.TrimSpace(g.Name) == "" {
			continue
		}
		if g.Color == "" || !parsedHexColor(g.Color) {
			g.Color = tabGroupColors[len(ts.groups)%len(tabGroupColors)]
		}
		ts.groups = append(ts.groups, &tabGroup{ID: g.ID, Name: g.Name, Color: g.Color, Collapsed: g.Collapsed})
	}

	keys := make([]string, 0, len(s.Tabs))
	for _, e := range s.Tabs {
		if e.Key != "" {
			keys = append(keys, e.Key)
		}
	}
	metas := a.tabMetaByKeys(keys)

	var cur *readerTab
	for i, e := range s.Tabs {
		m, ok := metas[e.Key]
		if !ok || !a.tabMetaUsable(m) {
			continue
		}
		tab := &readerTab{
			att:    m.id,
			key:    e.Key,
			title:  a.formatTabMetaTitle(m),
			author: m.author,
		}
		if e.Group != "" && a.tabGroupByID(e.Group) != nil {
			tab.group = e.Group
		}
		ts.list = append(ts.list, tab)
		if i == s.Cur {
			cur = tab
		}
	}
	a.normalizeTabGroups()
	if cur == nil {
		return
	}
	ts.cur = cur
	ts.seq++
	cur.used = ts.seq
}
