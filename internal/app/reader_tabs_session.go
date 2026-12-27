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
	Key    string          `json:"key"`
	Group  string          `json:"group,omitempty"`
	Kind   tabKind         `json:"kind,omitempty"`
	Pinned bool            `json:"pinned,omitempty"`
	Lib    *libTabState    `json:"lib,omitempty"`
	Adv    *advTabSnapshot `json:"adv,omitempty"`
	Item   int64           `json:"item,omitempty"`
}

type tabSessionGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Collapsed bool   `json:"collapsed,omitempty"`
}

type tabSession struct {
	Tabs       []tabSessionEntry `json:"tabs"`
	Cur        int               `json:"cur"`
	Groups     []tabSessionGroup `json:"groups,omitempty"`
	NoHome     bool              `json:"noHome,omitempty"`
	HomePinned *bool             `json:"homePinned,omitempty"`
	Home       *libTabState      `json:"home,omitempty"`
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
	a.saveWindowSession()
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
	a.restoreTabSessionData(s, true)
}

func (a *App) restoreTabSessionData(s tabSession, isFirst bool) {
	ts := a.tabs()
	ts.list = nil
	ts.cur = nil
	ts.groups = nil
	ts.liveLib = nil
	ts.noHome = s.NoHome
	ts.homePinInit = true
	if s.HomePinned != nil {
		ts.homePinned = *s.HomePinned
	} else {
		ts.homePinned = isFirst
	}
	if s.Home != nil {
		ts.homeState = cloneLibTabState(*s.Home)
	} else {
		ts.homeState = libTabState{}
	}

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
		if e.Kind == tabReader && e.Key != "" {
			keys = append(keys, e.Key)
		}
	}
	metas := a.tabMetaByKeys(keys)

	var cur *readerTab
	for i, e := range s.Tabs {
		var tab *readerTab
		switch e.Kind {
		case tabLibrary:
			st := libTabState{Nav: "lib"}
			if e.Lib != nil {
				st = cloneLibTabState(*e.Lib)
			}
			tab = &readerTab{
				key:    nextLibTabKey(),
				kind:   tabLibrary,
				pinned: e.Pinned,
				lib:    &st,
				title:  a.libStateTitle(st),
			}
		case tabNote:
			k := e.Key
			if k == "" {
				k = string(e.Kind) + ":" + nextLibTabKey()
			}
			tab = &readerTab{
				key:    k,
				kind:   e.Kind,
				pinned: e.Pinned,
				item:   e.Item,
				title:  a.noteTabTitle(e.Item),
			}
		case tabAdvanced:
			k := e.Key
			if k == "" {
				k = string(e.Kind) + ":" + nextLibTabKey()
			}
			tab = &readerTab{
				key:    k,
				kind:   e.Kind,
				pinned: e.Pinned,
				item:   e.Item,
				title:  tr("高级搜索"),
				adv:    cloneAdvTabSnapshot(e.Adv),
			}
		default:
			m, ok := metas[e.Key]
			if !ok || !a.tabMetaUsable(m) {
				continue
			}
			tab = &readerTab{
				att:    m.id,
				key:    e.Key,
				pinned: e.Pinned,
				title:  a.formatTabMetaTitle(m),
				author: m.author,
			}
		}
		if !tab.pinned && e.Group != "" && a.tabGroupByID(e.Group) != nil {
			tab.group = e.Group
		}
		ts.list = append(ts.list, tab)
		if i == s.Cur {
			cur = tab
		}
	}
	a.normalizeTabGroups()
	a.sortPinnedTabsFirst()

	if len(ts.list) == 0 && ts.noHome {
		ts.noHome = false
		if s.HomePinned == nil {
			ts.homePinned = isFirst
		}
	}
	if cur == nil && ts.noHome && len(ts.list) > 0 {
		cur = ts.list[0]
	}

	if cur == nil {
		ts.homePending = false
		if !ts.noHome && !isDefaultLibTabState(ts.homeState) && a.colOn != nil {
			a.applyLibrary(ts.homeState)
		}
		a.bumpTabs()
		return
	}

	ts.cur = cur
	ts.seq++
	cur.used = ts.seq
	ts.homePending = !ts.noHome && !isDefaultLibTabState(ts.homeState)
	if cur.kind == tabLibrary {
		ts.liveLib = cur
		if cur.lib != nil && a.colOn != nil {
			a.applyLibrary(*cur.lib)
		}
	} else if cur.kind == tabAdvanced {
		a.mergeExtraAdvTabs(cur)
		if cur.adv != nil {
			a.applyAdvTabSnapshot(cur.adv)
		} else {
			cur.adv = a.captureAdvTab()
		}
		cur.title = tr("高级搜索")
	}
	a.bumpTabs()
}
