package app

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/internal/xpi"
)

const (
	xpiBridgeDelay   = 150 * time.Millisecond
	xpiBridgeTimeout = 5 * time.Second
	xpiWatchInterval = time.Second
)

type xpiUIKind int

const (
	xpiUINotify xpiUIKind = iota
	xpiUIAlert
	xpiUIConfirm
	xpiUIPrompt
)

type xpiUIResult struct {
	ok    bool
	value string
}

type xpiUIRequest struct {
	kind   xpiUIKind
	plugin string
	title  string
	text   string
	draft  string
	value  string
	open   bool
	ok     bool
	done   chan xpiUIResult
}

func (r *xpiUIRequest) release(res xpiUIResult) {
	if r == nil || r.done == nil {
		return
	}
	select {
	case r.done <- res:
	default:
	}
}

type xpiBridgeSignals struct {
	rev    *ui.Signal[int]
	curReq *ui.Signal[*xpiUIRequest]
	open   *ui.Signal[bool]
	draft  *ui.Signal[string]
}

type xpiBridgeState struct {
	mu      sync.Mutex
	queue   []*xpiUIRequest
	cur     *xpiUIRequest
	ui      *xpiBridgeUI
	stopped bool
	painted bool

	stopCh   chan struct{}
	wakeCh   chan struct{}
	wg       sync.WaitGroup
	selSig   string
	selTimer *time.Timer
	selTries int
	lastSel  xpi.Selection

	changes int64
	hasBase bool
	items   map[int64]store.ItemStamp
	colls   map[int64]string
	sigs    *xpiBridgeSignals
}

func (b *xpiBridgeState) sig() *xpiBridgeSignals {
	if b.sigs == nil {
		b.sigs = &xpiBridgeSignals{
			rev:    ui.NewSignal(0),
			curReq: ui.NewSignal[*xpiUIRequest](nil),
			open:   ui.NewSignal(false),
			draft:  ui.NewSignal(""),
		}
	}
	return b.sigs
}

type xpiBridgeUI struct{ a *App }

func (u *xpiBridgeUI) push(req *xpiUIRequest) bool {
	if u == nil || u.a == nil {
		return false
	}
	a := u.a.activeApp()
	if a == nil {
		a = u.a
	}
	hb := &u.a.hostApp().xpiBridge
	hb.mu.Lock()
	stopped := hb.stopped
	hb.mu.Unlock()
	if stopped {
		return false
	}
	b := &a.xpiBridge
	b.mu.Lock()
	if b.stopped {
		b.mu.Unlock()
		return false
	}
	b.queue = append(b.queue, req)
	b.mu.Unlock()
	a.onUI(func() {
		bumpRev(b.sig().rev)
	})
	return true
}

func (u *xpiBridgeUI) Notify(plugin, text string) {
	u.push(&xpiUIRequest{kind: xpiUINotify, plugin: plugin, text: text})
}

func (u *xpiBridgeUI) Alert(plugin, title, text string) {
	req := &xpiUIRequest{kind: xpiUIAlert, plugin: plugin, title: title, text: text, done: make(chan xpiUIResult, 1)}
	if u.push(req) {
		<-req.done
	}
}

func (u *xpiBridgeUI) Confirm(plugin, title, text string) bool {
	req := &xpiUIRequest{kind: xpiUIConfirm, plugin: plugin, title: title, text: text, done: make(chan xpiUIResult, 1)}
	if !u.push(req) {
		return false
	}
	return (<-req.done).ok
}

func (u *xpiBridgeUI) Prompt(plugin, title, text, value string) (string, bool) {
	req := &xpiUIRequest{kind: xpiUIPrompt, plugin: plugin, title: title, text: text, value: value, done: make(chan xpiUIResult, 1)}
	if !u.push(req) {
		return "", false
	}
	res := <-req.done
	return res.value, res.ok
}

func (u *xpiBridgeUI) OpenURL(url string) {
	if u == nil || u.a == nil {
		return
	}
	b := &u.a.xpiBridge
	b.mu.Lock()
	stopped := b.stopped
	b.mu.Unlock()
	if stopped {
		return
	}
	u.a.openInBrowser(url)
}

func (u *xpiBridgeUI) ShowFile(path string) {
	if u == nil || u.a == nil {
		return
	}
	b := &u.a.xpiBridge
	b.mu.Lock()
	stopped := b.stopped
	b.mu.Unlock()
	if stopped {
		return
	}
	if u.a.imp.reveal != nil {
		u.a.imp.reveal(path)
		return
	}
	mygo.Shell.ShowItemInFolder(path)
}

func (a *App) startXPIBridge() {
	if a == nil || a.xpi == nil {
		return
	}
	b := &a.xpiBridge
	b.mu.Lock()
	if b.ui != nil {
		b.mu.Unlock()
		return
	}
	hook := &xpiBridgeUI{a: a}
	stop := make(chan struct{})
	wake := make(chan struct{}, 1)
	b.ui = hook
	b.stopCh = stop
	b.wakeCh = wake
	b.stopped = false
	b.mu.Unlock()
	a.xpi.SetUI(hook)
	b.wg.Add(1)
	go a.xpiWatchChanges(stop, wake)
}

func (a *App) stopXPIBridge() {
	if a == nil {
		return
	}
	b := &a.xpiBridge
	b.mu.Lock()
	if b.stopped {
		b.mu.Unlock()
		return
	}
	b.stopped = true
	stop := b.stopCh
	b.stopCh = nil
	reqs := b.queue
	b.queue = nil
	if b.cur != nil {
		reqs = append(reqs, b.cur)
		b.cur = nil
	}
	b.mu.Unlock()
	if b.selTimer != nil {
		b.selTimer.Stop()
	}
	a.stopPluginBarTimer()
	if stop != nil {
		close(stop)
	}
	b.wg.Wait()
	for _, req := range reqs {
		req.release(xpiUIResult{})
	}
}

func (a *App) pluginsChanged() {
	a.eachWindow(func(w *App) {
		w.refreshPluginBar()
		w.refreshPluginColumns()
		w.refreshPluginSections()
		w.invalidatePluginInfo(nil)
	})
	if !a.isLiveWindow() {
		a.refreshPluginBar()
		a.refreshPluginColumns()
		a.refreshPluginSections()
		a.invalidatePluginInfo(nil)
	}
	a.hostApp().xpiWakeWatcher()
}

func (a *App) xpiWakeWatcher() {
	if a == nil {
		return
	}
	b := &a.xpiBridge
	b.mu.Lock()
	wake := b.wakeCh
	b.mu.Unlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func (a *App) xpiHasRunningPlugins() bool {
	if a == nil || a.xpi == nil {
		return false
	}
	for _, p := range a.xpi.Plugins() {
		if p.State == xpiStateRunning || p.State == xpiStateStarting {
			return true
		}
	}
	return false
}

func (a *App) xpiFrame() {
	if a == nil || a.xpi == nil {
		return
	}
	c := ui.Current()
	b := &a.xpiBridge
	bs := b.sig()
	if !b.painted {
		b.painted = true
		c.Post(a.pluginsChanged)
	}
	ui.Effect(func() {
		a.sig().cur.Get()
		a.sig().selID.Get()
		a.lv().chosen.Len()
		a.xpiSyncSelection()
	})
	ui.Watch(bs.rev.Get, func(int, int) {
		a.xpiDrainToasts(c)
		a.xpiAdvanceQueue()
	})
	a.xpiDialogFrame()
}

func (a *App) xpiDrainToasts(c *ui.Context) {
	b := &a.xpiBridge
	b.mu.Lock()
	var texts []string
	keep := b.queue[:0]
	for _, req := range b.queue {
		if req.kind == xpiUINotify {
			texts = append(texts, req.text)
			continue
		}
		keep = append(keep, req)
	}
	b.queue = keep
	b.mu.Unlock()
	for _, text := range texts {
		c.Toast(text)
	}
}

func (a *App) xpiAdvanceQueue() {
	b := &a.xpiBridge
	bs := b.sig()
	b.mu.Lock()
	if b.cur == nil && len(b.queue) > 0 {
		req := b.queue[0]
		b.queue = b.queue[1:]
		req.open = true
		req.draft = req.value
		b.cur = req
	}
	req := b.cur
	b.mu.Unlock()
	if req == nil {
		return
	}
	if bs.curReq.Peek() != req {
		bs.draft.Set(req.draft)
		bs.curReq.Set(req)
		bs.open.Set(true)
	}
}

func (a *App) xpiDialogFrame() {
	b := &a.xpiBridge
	bs := b.sig()
	ui.DynamicOn(bs.curReq.Get, func(req *xpiUIRequest) {
		if req == nil {
			return
		}
		switch req.kind {
		case xpiUIAlert:
			marginAlert(bs.open, xpiDialogTitle(req), req.text,
				ui.AlertButton{Label: "好", OnClick: func() { a.xpiFinish(req, xpiUIResult{ok: true}) }})
		case xpiUIConfirm:
			marginAlert(bs.open, xpiDialogTitle(req), req.text,
				ui.AlertButton{Label: "取消", OnClick: func() { a.xpiFinish(req, xpiUIResult{ok: false}) }},
				ui.AlertButton{Label: "确定", OnClick: func() { a.xpiFinish(req, xpiUIResult{ok: true}) }})
		case xpiUIPrompt:
			a.xpiPromptFrame(req)
		}
	})
	ui.Watch(bs.open.Get, func(open, _ bool) {
		if !open {
			b.mu.Lock()
			req := b.cur
			b.mu.Unlock()
			if req != nil {
				ok := req.kind == xpiUIAlert
				a.xpiFinish(req, xpiUIResult{ok: ok})
			}
		}
	})
}

func (a *App) xpiPromptFrame(req *xpiUIRequest) {
	bs := a.xpiBridge.sig()
	submit := func() {
		v := bs.draft.Peek()
		req.ok = true
		req.value = v
		bs.open.Set(false)
		a.xpiFinish(req, xpiUIResult{ok: true, value: v})
	}
	cancel := func() {
		req.ok = false
		bs.open.Set(false)
		a.xpiFinish(req, xpiUIResult{ok: false})
	}
	marginModal(bs.open, func() {
		ui.Column().Style(s.Width(320), s.Gap(spacePair)).Children(func() {
			ui.Text(xpiDialogTitle(req)).Style(s.FontWeight(s.Bold))
			if req.text != "" {
				ui.Text(req.text).Style(s.TextColor(s.Palette.TextMuted))
			}
			ui.TextInputBase(bs.draft).OnSubmit(submit).AutoFocus().Label("输入")
			ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
				ui.Button("取消").OnClick(cancel)
				ui.PrimaryButton("确定").OnClick(submit)
			})
		})
	})
}

func xpiDialogTitle(req *xpiUIRequest) string {
	if strings.TrimSpace(req.title) != "" {
		return req.title
	}
	if strings.TrimSpace(req.plugin) != "" {
		return req.plugin
	}
	return "插件"
}

func (a *App) xpiFinish(req *xpiUIRequest, res xpiUIResult) {
	b := &a.xpiBridge
	bs := b.sig()
	b.mu.Lock()
	if b.cur == req {
		b.cur = nil
	}
	b.mu.Unlock()
	req.release(res)
	if bs.curReq.Peek() == req {
		bs.open.Set(false)
		bs.curReq.Set(nil)
	}
	a.xpiAdvanceQueue()
}

func (a *App) xpiSelectionSig() string {
	cur := a.sig().cur.Peek()
	selID := a.sig().selID.Peek()
	chosen := a.lv().chosen.PeekLen()
	att := int64(0)
	if tab := a.tabs().cur; tab != nil && tab.kind == tabReader {
		att = tab.att
	}
	var sig strings.Builder
	sig.WriteString(cur.kind)
	sig.WriteByte('|')
	sig.WriteString(strconv.FormatInt(cur.id, 10))
	sig.WriteByte('|')
	sig.WriteString(strconv.FormatInt(selID, 10))
	sig.WriteByte('|')
	sig.WriteString(strconv.Itoa(chosen))
	sig.WriteByte('|')
	sig.WriteString(strconv.FormatInt(att, 10))
	if chosen > 1 {
		ids := a.chosenIDs()
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			sig.WriteByte('|')
			sig.WriteString(strconv.FormatInt(id, 10))
		}
	}
	return sig.String()
}

func (a *App) xpiSyncSelection() {
	b := &a.xpiBridge
	sig := a.xpiSelectionSig()
	if b.selSig == sig {
		return
	}
	b.selSig = sig
	if b.selTimer != nil {
		b.selTimer.Stop()
	}
	a.stopPluginBarTimer()
	b.selTimer = time.AfterFunc(xpiBridgeDelay, func() {
		a.onUI(func() { a.xpiSendSelection() })
	})
}

func (a *App) xpiSendSelection() {
	if a == nil || a.xpi == nil {
		return
	}
	ids := a.chosenIDs()
	if ids == nil {
		ids = []int64{}
	}
	cur := a.sig().cur.Peek()
	sel := xpi.Selection{ItemIDs: ids, LibraryID: 1}
	if cur.kind == "coll" {
		sel.CollectionID = cur.id
	}
	if tab := a.tabs().cur; tab != nil && tab.kind == tabReader {
		sel.ReaderItemID = tab.att
	}
	b := &a.xpiBridge
	b.selTries++
	b.lastSel = sel
	a.refreshPluginBar()
	m := a.xpi
	a.bg(func() {
		ctx, cancel := xpiBridgeContext()
		time.AfterFunc(xpiBridgeTimeout, cancel)
		m.SetSelection(ctx, sel)
	})
}

func xpiBridgeContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), xpiBridgeTimeout)
}

func (a *App) xpiWatchChanges(stop <-chan struct{}, wake <-chan struct{}) {
	b := &a.xpiBridge
	defer b.wg.Done()
	var changes <-chan struct{}
	if a != nil && a.st != nil {
		var unsub func()
		changes, unsub = a.st.SubscribeChanges()
		defer unsub()
	}
	a.xpiPollChanges()
	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timerC = nil
		}
	}
	defer stopTimer()
	arm := func() {
		if timer == nil {
			timer = time.NewTimer(xpiBridgeDelay)
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(xpiBridgeDelay)
		}
		timerC = timer.C
	}
	for {
		select {
		case <-stop:
			return
		case <-wake:
			stopTimer()
			a.xpiPollChanges()
		case <-changes:
			if a.xpiHasRunningPlugins() {
				arm()
			}
		case <-timerC:
			timerC = nil
			a.xpiPollChanges()
		}
	}
}

func (a *App) xpiPollChanges() {
	if a == nil || a.st == nil {
		return
	}
	if !a.xpiHasRunningPlugins() {
		b := &a.xpiBridge
		b.mu.Lock()
		b.hasBase = false
		b.items = nil
		b.colls = nil
		b.mu.Unlock()
		return
	}
	n, err := a.st.ChangeCounter()
	if err != nil {
		return
	}
	b := &a.xpiBridge
	b.mu.Lock()
	base := !b.hasBase
	changed := base || n != b.changes
	b.mu.Unlock()
	if !changed {
		return
	}
	items, err := a.st.ItemStamps()
	if err != nil {
		return
	}
	colls, err := a.st.CollectionStamps()
	if err != nil {
		return
	}
	b.mu.Lock()
	oldItems, oldColls := b.items, b.colls
	b.items, b.colls = items, colls
	b.hasBase = true
	b.changes = n
	b.mu.Unlock()
	if base {
		return
	}
	a.xpiDispatchStamps(oldItems, items, oldColls, colls)
}

func (a *App) xpiDispatchStamps(oldItems, items map[int64]store.ItemStamp, oldColls, colls map[int64]string) {
	itemEvents := xbridgeStampEvents(oldItems, items)
	collEvents := xbridgeCollectionEvents(oldColls, colls)
	seen := map[int64]bool{}
	var touched []int64
	for _, ids := range itemEvents {
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				touched = append(touched, id)
			}
		}
	}
	sort.Slice(touched, func(i, j int) bool { return touched[i] < touched[j] })
	if m := a.xpi; m != nil {
		a.bg(func() {
			ctx, cancel := xpiBridgeContext()
			time.AfterFunc(xpiBridgeTimeout, cancel)
			for _, event := range []string{"add", "modify", "trash", "delete"} {
				if ids := itemEvents[event]; len(ids) > 0 {
					var extra map[string]any
					if event == "modify" {
						extra = xbridgeModifyExtra(oldItems, items, ids)
					}
					m.Notify(ctx, event, "item", ids, extra)
				}
			}
			for _, event := range []string{"add", "modify", "delete"} {
				if ids := collEvents[event]; len(ids) > 0 {
					m.Notify(ctx, event, "collection", ids, nil)
				}
			}
		})
	}
	if len(touched) > 0 {
		a.onUI(func() {
			a.invalidatePluginValues(touched)
			a.invalidatePluginInfo(touched)
		})
	}
}

func xbridgeStampEvents(prev, next map[int64]store.ItemStamp) map[string][]int64 {
	out := map[string][]int64{}
	for id, stamp := range next {
		old, ok := prev[id]
		switch {
		case !ok:
			out["add"] = append(out["add"], id)
		case !old.Deleted && stamp.Deleted:
			out["trash"] = append(out["trash"], id)
		case old.Modified != stamp.Modified || old.Version != stamp.Version || old.Deleted != stamp.Deleted || old.Color != stamp.Color:
			out["modify"] = append(out["modify"], id)
		}
	}
	for id := range prev {
		if _, ok := next[id]; !ok {
			out["delete"] = append(out["delete"], id)
		}
	}
	xbridgeSortEvents(out)
	return out
}

func xbridgeModifyExtra(prev, next map[int64]store.ItemStamp, ids []int64) map[string]any {
	var out map[string]any
	for _, id := range ids {
		old, cur := prev[id], next[id]
		if old.Color == cur.Color {
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		out[strconv.FormatInt(id, 10)] = map[string]any{"changed": map[string]any{"annotationColor": old.Color}}
	}
	return out
}

func xbridgeCollectionEvents(prev, next map[int64]string) map[string][]int64 {
	out := map[string][]int64{}
	for id, stamp := range next {
		old, ok := prev[id]
		if !ok {
			out["add"] = append(out["add"], id)
			continue
		}
		if old != stamp {
			out["modify"] = append(out["modify"], id)
		}
	}
	for id := range prev {
		if _, ok := next[id]; !ok {
			out["delete"] = append(out["delete"], id)
		}
	}
	xbridgeSortEvents(out)
	return out
}

func xbridgeSortEvents(events map[string][]int64) {
	for _, ids := range events {
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	}
}

func (a *App) pluginReaderChanged(itemID int64, event string) {
	if a == nil || a.xpi == nil {
		return
	}
	m := a.xpi
	a.bg(func() {
		m.NotifyReader(context.Background(), itemID, event)
	})
}
