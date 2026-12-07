//go:build mygo_v0_pending

package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
	"gotero/internal/cite"
	"gotero/internal/icons"
	"gotero/internal/store"
)

type autobibTargetState struct {
	count int
	err   string
	at    time.Time
	done  bool
}

type autobibCache struct {
	mu      sync.Mutex
	targets []autobib.Target
	states  map[string]autobibTargetState
	loaded  bool
	loading bool
}

var autobibState autobibCache

type autobibScope struct {
	id    int64
	name  string
	label string
}

func (w *autobibCache) view(a *App) ([]autobib.Target, map[string]autobibTargetState) {
	w.mu.Lock()
	start := false
	if !w.loaded && !w.loading && a.st != nil {
		w.loading = true
		start = true
	}
	targets := append([]autobib.Target(nil), w.targets...)
	states := make(map[string]autobibTargetState, len(w.states))
	for k, v := range w.states {
		states[k] = v
	}
	w.mu.Unlock()
	if start {
		a.loadAutobib()
	}
	return targets, states
}

func (a *App) loadAutobib() {
	a.bg(func() {
		list, err := autobib.Load(a.st)
		if err != nil {
			a.logf("autobib load: %v", err)
		}
		autobibState.mu.Lock()
		autobibState.targets = list
		if autobibState.states == nil {
			autobibState.states = map[string]autobibTargetState{}
		}
		autobibState.loaded = true
		autobibState.loading = false
		autobibState.mu.Unlock()
		a.onUI(func() {})
	})
}

func (w *autobibCache) record(results []autobib.Result) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.states == nil {
		w.states = map[string]autobibTargetState{}
	}
	now := time.Now()
	for _, r := range results {
		if r.Target.ID == "" {
			continue
		}
		st := autobibTargetState{count: r.Count, at: now, done: true}
		if r.Err != nil {
			st.err = r.Err.Error()
		}
		w.states[r.Target.ID] = st
	}
}

func (w *autobibCache) add(tg autobib.Target) []autobib.Target {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.targets = append(w.targets, tg)
	w.loaded = true
	return append([]autobib.Target(nil), w.targets...)
}

func (w *autobibCache) remove(id string) []autobib.Target {
	w.mu.Lock()
	defer w.mu.Unlock()
	kept := make([]autobib.Target, 0, len(w.targets))
	for _, tg := range w.targets {
		if tg.ID != id {
			kept = append(kept, tg)
		}
	}
	w.targets = kept
	delete(w.states, id)
	return append([]autobib.Target(nil), kept...)
}

func (w *autobibCache) pathTaken(path string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	want := filepath.Clean(path)
	for _, tg := range w.targets {
		if filepath.Clean(tg.Path) == want {
			return true
		}
	}
	return false
}
func autobibShortPath(path, home string) string {
	path = strings.TrimSpace(path)
	if home == "" || path == "" {
		return path
	}
	if path == home {
		return "~"
	}
	for _, sep := range []string{"/", "\\"} {
		if strings.HasPrefix(path, home+sep) {
			return "~" + strings.TrimPrefix(path, home)
		}
	}
	return path
}

func autobibThousands(n int) string {
	if n < 0 {
		return "-" + autobibThousands(-n)
	}
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func autobibFormatLabel(format string) string {
	if format == autobib.FormatBibLaTeX {
		return "BibLaTeX"
	}
	return "BibTeX"
}

func autobibStatusText(st autobibTargetState) (string, bool) {
	if !st.done {
		return "等待第一次导出", false
	}
	if st.err != "" {
		return st.err, true
	}
	return st.at.Format("15:04") + " 更新，" + autobibThousands(st.count) + " 条", false
}

func autobibTargetLine(tg autobib.Target, st autobibTargetState) (string, bool) {
	status, danger := autobibStatusText(st)
	scope := tg.ScopeName
	if scope == "" {
		scope = "我的文库"
	}
	return scope + " · " + autobibFormatLabel(tg.Format) + " · " + status, danger
}

func autobibScopes(colls []store.Collection) []autobibScope {
	out := []autobibScope{{name: "我的文库", label: "我的文库"}}
	var walk func(parent int64, depth int, seen map[int64]bool)
	walk = func(parent int64, depth int, seen map[int64]bool) {
		for _, c := range colls {
			if c.Parent != parent || seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			out = append(out, autobibScope{id: c.ID, name: c.Name, label: strings.Repeat("  ", depth) + c.Name})
			walk(c.ID, depth+1, seen)
		}
	}
	walk(0, 0, map[int64]bool{})
	seen := map[string]int{}
	for i := range out {
		seen[out[i].label]++
		if n := seen[out[i].label]; n > 1 {
			out[i].label = fmt.Sprintf("%s（%d）", out[i].label, n)
		}
	}
	return out
}

func autobibScopeLabels(scopes []autobibScope) []string {
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		out = append(out, s.label)
	}
	return out
}

func autobibScopeIndex(scopes []autobibScope, label string) int {
	for i, s := range scopes {
		if s.label == label {
			return i
		}
	}
	return 0
}

func autobibScopePick(scopes []autobibScope, coll int64) int {
	for i, s := range scopes {
		if s.id == coll {
			return i
		}
	}
	return 0
}

func (a *App) autobibSettings(c *ui.Context) {
	th := c.Theme()
	targets, states := autobibState.view(a)
	home, _ := os.UserHomeDir()
	a.settingsCap(c, tr("自动导出 .bib"), nil)
	a.settingsCard(c, func() {
		if len(targets) == 0 {
			a.settingsRow(c, tr("还没有自动导出任务"), tr("添加后，文库一有变化就会重写对应的 .bib 文件"), nil)
		}
		for i, tg := range targets {
			if i > 0 {
				a.settingsRowSep(c)
			}
			a.autobibTargetRow(c, th, tg, states[tg.ID], home)
		}
		a.settingsRowSep(c)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(9, 14).MinHeight(40).Children(func() {
			addBtn := ui.Button(c.Key("autobib.add"), "").Label(tr("添加自动导出…"))
			addBtn.Children(func() {
				ui.Icon(c, icons.Get("plus")).FontSize(14)
				ui.Text(c, tr("添加自动导出…")).FontSize(settingsRowLabel).SingleLine()
			})
			if addBtn.Clicked() {
				a.openAutobibDialog(0)
			}
		})
	})
}

func (a *App) autobibTargetRow(c *ui.Context, th *ui.Theme, tg autobib.Target, st autobibTargetState, home string) {
	text, danger := autobibTargetLine(tg, st)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(40).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, autobibShortPath(tg.Path, home)).FontSize(settingsRowLabel).FontFeatures("tnum").LineHeight(1.23).SingleLine()
			line := ui.Text(c, text).FontSize(settingsRowDesc).LineHeight(1.42).SingleLine()
			if danger {
				line.TextColor(th.Danger)
			} else {
				line.TextColor(th.TextMuted)
			}
		})
		ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			if ui.Button(c.Key("autobib.reveal."+tg.ID), revealLabel()).Clicked() {
				a.revealPathInFinder(tg.Path)
			}
			if ui.Button(c.Key("autobib.sync."+tg.ID), tr("立刻导出")).Clicked() {
				a.autobibSyncOne(tg)
			}
			if ui.Button(c.Key("autobib.remove."+tg.ID), tr("删除")).Clicked() {
				a.autobibRemove(tg.ID)
			}
		})
	})
}

func (a *App) autobibResults(assigned int, results []autobib.Result) {
	autobibState.record(results)
	if assigned > 0 {
		a.refreshLibrary(a.selID)
	}
}

func (a *App) autobibSyncOne(tg autobib.Target) {
	if a.st == nil {
		return
	}
	a.bg(func() {
		res := autobib.SyncOne(context.Background(), a.st, tg)
		a.onUI(func() { a.autobibResults(0, []autobib.Result{res}) })
	})
}

func (a *App) autobibRemove(id string) {
	list := autobibState.remove(id)
	if a.st == nil {
		return
	}
	a.bg(func() {
		if err := autobib.Save(a.st, list); err != nil {
			a.logf("autobib save: %v", err)
		}
	})
	a.onUI(func() {})
}

func (a *App) autobibSave(list []autobib.Target) {
	if a.st == nil {
		return
	}
	a.bg(func() {
		if err := autobib.Save(a.st, list); err != nil {
			a.logf("autobib save: %v", err)
		}
	})
}

func (a *App) autobibKeys(ids []int64) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		data, err := a.st.ItemData(id)
		if err != nil {
			continue
		}
		key, _ := data["citationKey"].(string)
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out = append(out, key)
	}
	return out
}

func (a *App) citekeyMenuItem(b *itemMenuBuild, ids []int64) {
	if a.st == nil {
		return
	}
	if b.Item("复制引用键").Disabled(len(a.regularIDs(ids)) == 0).Chosen() {
		a.afterBuild(func() {
			keys := a.autobibKeys(ids)
			if len(keys) == 0 {
				a.setStatus("引用键还没生成好，过几秒再试")
				return
			}
			if err := a.writeClipboard(cite.Content{Text: strings.Join(keys, ",")}); err != nil {
				a.setStatus("剪贴板出错：" + err.Error())
				return
			}
			a.setStatus(fmt.Sprintf("已复制 %d 个引用键", len(keys)))
		})
	}
}

func (a *App) autobibCollMenuItem(m *ui.Menu, id int64) {
	if m.Item("自动导出为 .bib…").Chosen() {
		a.afterBuild(func() { a.openAutobibDialog(id) })
	}
}

func autobibNewID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

type autobibDialog struct {
	a      *App
	win    *mygo.Window
	scopes []autobibScope
	labels []string
	scope  int
	shown  string
	format int
	path   string
	dup    bool
}

var autobibDlg *autobibDialog

func (a *App) openAutobibDialog(coll int64) {
	if a.st == nil {
		return
	}
	if autobibDlg != nil {
		if autobibDlg.win != nil {
			autobibDlg.win.Focus()
		}
		return
	}
	colls := a.colls
	if len(colls) == 0 {
		colls, _ = a.st.ListCollections()
	}
	d := &autobibDialog{a: a, scopes: autobibScopes(colls)}
	d.labels = autobibScopeLabels(d.scopes)
	d.scope = autobibScopePick(d.scopes, coll)
	d.shown = d.labels[d.scope]
	d.win = a.wordDlgWindow("自动导出 .bib", 440, 264, d.view)
	d.win.OnClosed(func() {
		if autobibDlg == d {
			autobibDlg = nil
		}
	})
	autobibDlg = d
	mygo.App.Focus()
	d.win.Show()
	d.win.Focus()
}

func (d *autobibDialog) scopeIndex() int {
	if d.scope < 0 || d.scope >= len(d.scopes) {
		return 0
	}
	return d.scope
}

func (d *autobibDialog) formatKey() string {
	if d.format == 1 {
		return autobib.FormatBibLaTeX
	}
	return autobib.FormatBibTeX
}

func (d *autobibDialog) setPath(path string) {
	fill := func() {
		d.path = path
		d.dup = autobibState.pathTaken(path)
	}
	if d.win != nil {
		d.win.Update(fill)
		return
	}
	fill()
}

func (d *autobibDialog) refresh() {
	if d.win != nil {
		d.win.Update(func() {})
	}
}

func (d *autobibDialog) close() {
	if autobibDlg == d {
		autobibDlg = nil
	}
	if d.win != nil {
		d.win.Close()
	}
}

func (d *autobibDialog) pick() {
	a := d.a
	name := d.scopes[d.scopeIndex()].name + ".bib"
	a.bg(func() {
		path, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       "自动导出 .bib",
			DefaultPath: name,
			Filters:     []mygo.FileFilter{{Name: "BibTeX", Extensions: []string{"bib"}}},
		})
		if err != nil || path == "" {
			return
		}
		d.setPath(path)
	})
}

func (d *autobibDialog) add() {
	a := d.a
	path := strings.TrimSpace(d.path)
	if path == "" || a.st == nil {
		return
	}
	if autobibState.pathTaken(path) {
		d.dup = true
		d.refresh()
		return
	}
	sc := d.scopes[d.scopeIndex()]
	key := ""
	if sc.id != 0 {
		if _, k, err := a.st.CollectionRef(sc.id); err == nil {
			key = k
		}
	}
	tg := autobib.Target{
		ID:            autobibNewID(),
		Path:          path,
		Format:        d.formatKey(),
		LibraryID:     a.userLib(context.Background()),
		CollectionKey: key,
		ScopeName:     sc.name,
	}
	list := autobibState.add(tg)
	a.autobibSave(list)
	if a.autobib != nil {
		a.autobib.Kick()
	}
	d.close()
	a.onUI(func() {})
}

func (d *autobibDialog) view(c *ui.Context) {
	th := c.Theme()
	ui.Column(c).Fill().Background(th.Surface).Children(func() {
		wordDlgHeader(c, "自动导出 .bib")
		ui.Column(c).Grow(1).Padding(16, 20).Gap(12).Children(func() {
			d.viewScope(c)
			d.viewFormat(c)
			d.viewFile(c)
			ui.Text(c, "子分类里的文献也会导出").FontSize(11).TextColor(th.TextMuted)
			if d.dup {
				ui.Text(c, "这个文件已经在自动导出了").FontSize(11).TextColor(th.Danger)
			}
		})
		ui.Divider(c)
		ui.Row(c).Height(52).Shrink(0).AlignItems(ui.Center).Padding(0, 20).Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c.Key("autobib-cancel"), "取消").Clicked() {
				d.close()
			}
			if ui.PrimaryButton(c.Key("autobib-add"), "添加").Disabled(strings.TrimSpace(d.path) == "").Clicked() {
				d.add()
			}
		})
	})
}

func (d *autobibDialog) viewScope(c *ui.Context) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, "范围").FontSize(12).Width(44)
		if marginSelect(c.Key("autobib-scope"), &d.shown, d.labels).FontSize(12).Grow(1).Label("范围").Changed() {
			d.scope = autobibScopeIndex(d.scopes, d.shown)
		}
	})
}

func (d *autobibDialog) viewFormat(c *ui.Context) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, "格式").FontSize(12).Width(44)
		ui.Segmented(c.Key("autobib-format"), &d.format, "BibTeX", "BibLaTeX").FontSize(12).Label("格式")
	})
}

func (d *autobibDialog) viewFile(c *ui.Context) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, "文件").FontSize(12).Width(44)
		if ui.TextInput(c.Key("autobib-path"), &d.path).FontSize(12).Grow(1).Label("文件").Changed() {
			d.dup = strings.TrimSpace(d.path) != "" && autobibState.pathTaken(d.path)
		}
		if ui.Button(c.Key("autobib-pick"), "选择…").Clicked() {
			d.pick()
		}
	})
}
