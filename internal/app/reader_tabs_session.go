package app

import (
	"context"
	"encoding/json"
	"os"
	"strings"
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
	var cur *readerTab
	for i, e := range s.Tabs {
		id := a.itemIDByKeyAny(e.Key)
		if !a.attachmentUsable(id) {
			continue
		}
		tab := &readerTab{att: id, key: e.Key, title: a.tabTitle(id, e.Key), author: a.tabAuthor(id)}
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
