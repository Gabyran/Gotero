package app

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
)

const windowSessionPref = "windows.session"

type windowSession struct {
	ID   string            `json:"id"`
	Conf map[string]string `json:"conf,omitempty"`
	Tabs tabSession        `json:"tabs"`
}

type savedWindows struct {
	Next     int               `json:"next"`
	MainID   string            `json:"mainId,omitempty"`
	MainConf map[string]string `json:"mainConf,omitempty"`
	Windows  []windowSession   `json:"windows"`
}

type closedWindow struct {
	seq     int64
	session windowSession
}

func boolPtr(v bool) *bool { return &v }

func (a *App) buildTabSession(isFirst bool) tabSession {
	ts := a.tabs()
	ts.ensureDefaultHomePin(isFirst)
	a.pruneTabGroups()
	if ts.cur == nil && !ts.noHome && a.colOn != nil {
		ts.homeState = a.captureLiveLibrary()
	} else if ts.cur != nil && ts.cur.kind == tabLibrary && a.colOn != nil {
		snap := a.captureLiveLibrary()
		if ts.cur.lib == nil {
			ts.cur.lib = &snap
		} else {
			*ts.cur.lib = snap
		}
		ts.cur.title = a.libStateTitle(snap)
	}

	s := tabSession{
		Cur:    -1,
		NoHome: ts.noHome,
	}
	if !ts.noHome {
		if ts.homePinned != isFirst {
			s.HomePinned = boolPtr(ts.homePinned)
		}
		if !isDefaultLibTabState(ts.homeState) {
			cp := cloneLibTabState(ts.homeState)
			s.Home = &cp
		}
	}
	for i, t := range ts.list {
		if t == nil {
			continue
		}
		e := tabSessionEntry{
			Key:    t.key,
			Group:  t.group,
			Kind:   t.kind,
			Pinned: t.pinned,
			Item:   t.item,
		}
		if t.kind == tabLibrary {
			e.Key = ""
			var st libTabState
			if t.lib != nil {
				st = cloneLibTabState(*t.lib)
			} else {
				st = libTabState{Nav: "lib"}
			}
			e.Lib = &st
		}
		if t == ts.cur {
			s.Cur = len(s.Tabs)
		}
		_ = i
		s.Tabs = append(s.Tabs, e)
	}
	for _, g := range ts.groups {
		s.Groups = append(s.Groups, tabSessionGroup{ID: g.ID, Name: g.Name, Color: g.Color, Collapsed: g.Collapsed})
	}
	return s
}

func (a *App) buildWindowSession() windowSession {
	var conf map[string]string
	a.mu.Lock()
	if len(a.conf) > 0 {
		conf = maps.Clone(a.conf)
	}
	id := a.winID
	a.mu.Unlock()
	return windowSession{
		ID:   id,
		Conf: conf,
		Tabs: a.buildTabSession(false),
	}
}

func (a *App) saveWindowSession() {
	if a == nil {
		return
	}
	wc := a.windows()
	wc.mu.Lock()
	if wc.restoring || wc.quitting || len(wc.apps) == 0 {
		wc.mu.Unlock()
		return
	}
	host := wc.host
	apps := slices.Clone(wc.apps)
	nextID := wc.nextID
	wc.mu.Unlock()

	if host == nil || host.st == nil {
		return
	}

	first := apps[0]
	firstTabs := first.buildTabSession(true)
	if rawTabs, err := json.Marshal(firstTabs); err == nil {
		_ = host.st.SetPref(tabSessionPref, string(rawTabs))
	}

	sw := savedWindows{Next: nextID}
	first.mu.Lock()
	if first.winID != "" {
		sw.MainID = first.winID
	}
	if len(first.conf) > 0 {
		sw.MainConf = maps.Clone(first.conf)
	}
	first.mu.Unlock()

	for _, w := range apps[1:] {
		if w == nil {
			continue
		}
		sw.Windows = append(sw.Windows, w.buildWindowSession())
	}

	if sw.Next == 0 && sw.MainID == "" && len(sw.MainConf) == 0 && len(sw.Windows) == 0 {
		if host.st.PrefBool(prefWindowsRestoreSession, true) && host.st.Pref(windowSessionPref, "") != "" {
			_ = host.st.SetPref(windowSessionPref, "")
		}
		return
	}
	if rawWin, err := json.Marshal(sw); err == nil {
		_ = host.st.SetPref(windowSessionPref, string(rawWin))
	}
}

func (a *App) restoreWindows() {
	if a == nil || a.st == nil {
		return
	}
	wc := a.windows()
	if a != wc.host {
		return
	}

	var sw savedWindows
	hasWinSession := false
	if raw := strings.TrimSpace(a.st.Pref(windowSessionPref, "")); raw != "" {
		if json.Unmarshal([]byte(raw), &sw) == nil {
			hasWinSession = true
			wc.mu.Lock()
			if sw.Next > wc.nextID {
				wc.nextID = sw.Next
			}
			wc.mu.Unlock()
		}
	}

	if !a.st.PrefBool(prefWindowsRestoreSession, true) {
		ts := a.tabs()
		ts.list = nil
		ts.cur = nil
		ts.groups = nil
		ts.noHome = false
		ts.homePinInit = true
		ts.homePinned = true
		ts.liveLib = nil
		a.bumpTabs()
		return
	}

	wc.mu.Lock()
	wc.restoring = true
	wc.mu.Unlock()
	defer func() {
		wc.mu.Lock()
		wc.restoring = false
		wc.mu.Unlock()
	}()

	a.closeSecondaryWindowsForMigration()

	if hasWinSession {
		a.mu.Lock()
		if sw.MainID != "" {
			a.winID = sw.MainID
		}
		if len(sw.MainConf) > 0 {
			a.conf = maps.Clone(sw.MainConf)
		}
		a.mu.Unlock()
		if len(sw.MainConf) > 0 {
			a.reloadWindowPrefs()
		}
	}

	a.restoreTabSession()

	if hasWinSession {
		for i := range sw.Windows {
			ws := sw.Windows[i]
			a.openMainWindow(newWindowOptions{Session: &ws})
		}
		wc.active.Store(a)
	}
}

func (a *App) nextCloseSeq() int64 {
	if a == nil {
		return 0
	}
	wc := a.windows()
	return atomic.AddInt64(&wc.closeSeq, 1)
}

func (a *App) lastClosedWindowSeq() int64 {
	if a == nil {
		return 0
	}
	wc := a.windows()
	wc.mu.Lock()
	defer wc.mu.Unlock()
	if len(wc.closed) == 0 {
		return 0
	}
	return wc.closed[len(wc.closed)-1].seq
}

func (a *App) reopenClosedWindow() *App {
	if a == nil {
		return nil
	}
	wc := a.windows()
	wc.mu.Lock()
	if len(wc.closed) == 0 {
		wc.mu.Unlock()
		return nil
	}
	cw := wc.closed[len(wc.closed)-1]
	wc.closed = wc.closed[:len(wc.closed)-1]
	inUse := false
	if cw.session.ID != "" {
		for _, w := range wc.apps {
			if w != nil && w.winID == cw.session.ID {
				inUse = true
				break
			}
		}
	}
	wc.mu.Unlock()

	sess := cw.session
	if inUse {
		sess.ID = ""
	}
	return a.openMainWindow(newWindowOptions{Session: &sess})
}

func (a *App) reopenLastClosed() {
	if a == nil {
		return
	}
	ts := a.tabs()
	var tabSeq int64
	if len(ts.closed) > 0 {
		tabSeq = ts.closed[len(ts.closed)-1].seq
	}
	winSeq := a.lastClosedWindowSeq()

	if winSeq > 0 && (len(ts.closed) == 0 || winSeq > tabSeq) {
		a.reopenClosedWindow()
		return
	}
	if len(ts.closed) == 0 {
		return
	}

	last := ts.closed[len(ts.closed)-1]
	hasSpecial := false
	for _, c := range last.tabs {
		if c.noHome || c.kind != tabReader {
			hasSpecial = true
			break
		}
	}
	if !hasSpecial {
		a.undoCloseTab()
		return
	}

	ts.closed = ts.closed[:len(ts.closed)-1]
	for _, c := range last.tabs {
		switch {
		case c.noHome:
			ts.noHome = false
			ts.homePinned = c.pinned
			if c.lib != nil {
				ts.homeState = cloneLibTabState(*c.lib)
			}
			a.selectTab(nil)
		case c.kind == tabLibrary:
			st := libTabState{Nav: "lib"}
			if c.lib != nil {
				st = cloneLibTabState(*c.lib)
			}
			t := a.openLibraryTab(st)
			if t != nil {
				if c.pinned {
					a.setTabPinned(t, true)
				}
				a.moveTab(t, clampInt(c.index, 0, max(0, len(ts.list)-1)))
			}
		default:
			t := a.reopenClosedTab(c)
			if t != nil && c.pinned {
				a.setTabPinned(t, true)
			}
		}
	}
	a.saveTabSession()
	a.bumpTabs()
}
