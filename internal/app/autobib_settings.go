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
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
	"gotero/internal/bibfields"
	"gotero/internal/cite"
	"gotero/internal/icons"
	"gotero/internal/store"
)

const autobibLabelWidth = 44

type autobibTargetState struct {
	count int
	err   string
	at    time.Time
	done  bool
}

type autobibCache struct {
	once    sync.Once
	rev     *ui.Signal[int]
	mu      sync.Mutex
	targets []autobib.Target
	states  map[string]autobibTargetState
	loaded  bool
	loading bool
}

var autobibState autobibCache

func (w *autobibCache) sig() *ui.Signal[int] {
	w.once.Do(func() {
		w.rev = ui.NewSignal(0)
	})
	return w.rev
}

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
		a.onUI(func() { bumpRev(autobibState.sig()) })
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
	str := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i := 0; i < len(str); i++ {
		if i > 0 && (len(str)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(str[i])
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
		return tr("等待第一次导出"), false
	}
	if st.err != "" {
		return st.err, true
	}
	return trf("%s 更新，%s 条", st.at.Format("15:04"), autobibThousands(st.count)), false
}

func autobibTargetLine(tg autobib.Target, st autobibTargetState) (string, bool) {
	status, danger := autobibStatusText(st)
	scope := tg.ScopeName
	if scope == "" {
		scope = tr("我的文库")
	}
	return scope + " · " + autobibFormatLabel(tg.Format) + " · " + status, danger
}

func autobibScopes(colls []store.Collection) []autobibScope {
	out := []autobibScope{{name: tr("我的文库"), label: tr("我的文库")}}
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
			out[i].label = trf("%s（%d）", out[i].label, n)
		}
	}
	return out
}

func autobibScopeLabels(scopes []autobibScope) []string {
	out := make([]string, 0, len(scopes))
	for _, sc := range scopes {
		out = append(out, sc.label)
	}
	return out
}

func autobibScopeIndex(scopes []autobibScope, label string) int {
	for i, sc := range scopes {
		if sc.label == label {
			return i
		}
	}
	return 0
}

func autobibScopePick(scopes []autobibScope, coll int64) int {
	for i, sc := range scopes {
		if sc.id == coll {
			return i
		}
	}
	return 0
}

func (a *App) autobibSettings() {
	rev := autobibState.sig()
	home, _ := os.UserHomeDir()
	a.settingsCap(tr("自动导出 .bib"), nil)
	a.settingsCard(func() {
		ui.DynamicOn(rev.Get, func(int) {
			targets, states := autobibState.view(a)
			if len(targets) == 0 {
				a.settingsRow(tr("还没有自动导出任务"), tr("添加后，文库一有变化就会重写对应的 .bib 文件"), nil)
			}
			for i, tg := range targets {
				if i > 0 {
					a.settingsRowSep()
				}
				a.autobibTargetRow(tg, states[tg.ID], home)
			}
		})
		a.settingsRowSep()
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(spaceGroup, spaceInset), s.MinHeight(40)).Children(func() {
			ui.Button("").Label(tr("添加自动导出…")).OnClick(func() {
				a.openAutobibDialog(0)
			}).Children(func() {
				ui.Icon(icons.Get("plus")).Style(s.FontSize(14))
				ui.Text(tr("添加自动导出…")).Style(s.FontSize(settingsRowLabel), s.SingleLine(true))
			})
		})
	})
}

func (a *App) autobibTargetRow(tg autobib.Target, st autobibTargetState, home string) {
	text, danger := autobibTargetLine(tg, st)
	descCol := s.Palette.TextMuted
	if danger {
		descCol = s.Palette.Danger
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spacePair), s.Padding(spaceGroup, spaceInset), s.MinHeight(40)).Children(func() {
		ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Text(autobibShortPath(tg.Path, home)).Style(s.FontSize(settingsRowLabel), s.FontFeatures("tnum"), s.LineHeight(1.23), s.SingleLine(true))
			ui.Text(text).Style(s.FontSize(settingsRowDesc), s.LineHeight(1.42), s.SingleLine(true), s.TextColor(descCol))
		})
		ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			if tg.Omit == bibfields.ByType {
				ui.Button(tr("字段…")).OnClick(a.openBibFields)
			}
			ui.Button(revealLabel()).OnClick(func() {
				a.revealPathInFinder(tg.Path)
			})
			ui.Button(tr("立刻导出")).OnClick(func() {
				a.autobibSyncOne(tg)
			})
			ui.Button(tr("删除")).OnClick(func() {
				a.autobibRemove(tg.ID)
			})
		})
	})
}

func (a *App) autobibResults(assigned int, results []autobib.Result) {
	autobibState.record(results)
	bumpRev(autobibState.sig())
	if assigned > 0 {
		a.refreshLibrary(a.sig().selID.Peek())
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
	bumpRev(autobibState.sig())
	if a.st == nil {
		return
	}
	a.bg(func() {
		if err := autobib.Save(a.st, list); err != nil {
			a.logf("autobib save: %v", err)
		}
	})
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
	b.Item(tr("复制引用键")).Disabled(len(a.regularIDs(ids)) == 0).OnClick(func() {
		keys := a.autobibKeys(ids)
		if len(keys) == 0 {
			a.setStatus(tr("引用键还没生成好，过几秒再试"))
			return
		}
		if err := a.writeClipboard(cite.Content{Text: strings.Join(keys, ",")}); err != nil {
			a.setStatus(trf("剪贴板出错：%s", err.Error()))
			return
		}
		a.setStatus(trf("已复制 %d 个引用键", len(keys)))
	})
}

func (a *App) autobibCollMenuItem(m *ui.Menu, id int64) {
	m.Item(tr("自动导出为 .bib…")).OnClick(func() {
		a.openAutobibDialog(id)
	})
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
	shown  *ui.Signal[string]
	format *ui.Signal[int]
	path   *ui.Signal[string]
	dup    *ui.Signal[bool]
	omit   string
	fields *bibFieldPicker
}

const (
	autobibDialogWidth      = 440
	autobibDialogHeight     = 364
	autobibDialogGridHeight = 60
)

var autobibDlg *autobibDialog

func (a *App) openAutobibDialog(coll int64) {
	if a.st == nil || a.win == nil && a.settingsWin == nil {
		return
	}
	if autobibDlg != nil {
		if autobibDlg.win != nil {
			autobibDlg.win.Focus()
		}
		return
	}
	d := a.newAutobibDialog(coll)
	d.win = a.wordDlgWindow(tr("自动导出 .bib"), autobibDialogWidth, autobibDialogHeight-autobibDialogGridHeight, d.view)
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

func (a *App) newAutobibDialog(coll int64) *autobibDialog {
	colls := a.sig().colls.Peek()
	if len(colls) == 0 {
		colls, _ = a.st.ListCollections()
	}
	scopes := autobibScopes(colls)
	labels := autobibScopeLabels(scopes)
	pickIdx := autobibScopePick(scopes, coll)
	d := &autobibDialog{
		a:      a,
		scopes: scopes,
		labels: labels,
		scope:  pickIdx,
		shown:  ui.NewSignal(labels[pickIdx]),
		format: ui.NewSignal(0),
		path:   ui.NewSignal(""),
		dup:    ui.NewSignal(false),
	}
	d.fields = newBibFieldPicker("", func(omit string) {
		d.omit = omit
		d.fitFields()
	})
	return d
}

func (d *autobibDialog) fitFields() {
	if d.win == nil {
		return
	}
	height := autobibDialogHeight
	if d.fields.shown.Peek() != tr(bibFieldsCustom) {
		height -= autobibDialogGridHeight
	}
	d.win.SetSize(autobibDialogWidth, height)
}

func (d *autobibDialog) scopeIndex() int {
	if d.scope < 0 || d.scope >= len(d.scopes) {
		return 0
	}
	return d.scope
}

func (d *autobibDialog) formatKey() string {
	if d.format.Peek() == 1 {
		return autobib.FormatBibLaTeX
	}
	return autobib.FormatBibTeX
}

func (d *autobibDialog) setPath(path string) {
	fill := func() {
		d.path.Set(path)
		d.dup.Set(autobibState.pathTaken(path))
	}
	if d.win != nil {
		d.win.Update(fill)
		return
	}
	fill()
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
			Title:       tr("自动导出 .bib"),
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
	path := strings.TrimSpace(d.path.Peek())
	if path == "" || a.st == nil {
		return
	}
	if autobibState.pathTaken(path) {
		d.dup.Set(true)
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
		Omit:          d.omit,
	}
	list := autobibState.add(tg)
	a.autobibSave(list)
	if a.autobib != nil {
		a.autobib.Kick()
	}
	d.close()
	a.onUI(func() { bumpRev(autobibState.sig()) })
}

func (d *autobibDialog) view() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface)).Children(func() {
		wordDlgHeader(tr("自动导出 .bib"))
		ui.Column().Style(s.Grow(1), s.Padding(spaceInset, spaceEdge), s.Gap(spacePair)).Children(func() {
			d.viewScope()
			d.viewFormat()
			d.viewFile()
			d.viewFields()
			ui.Text(tr("子分类里的文献也会导出")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Show(d.dup, func() {
				ui.Text(tr("这个文件已经在自动导出了")).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
			})
		})
		ui.Divider()
		ui.Row().Style(s.Height(52), s.NoShrink(true), s.Align(s.Center), s.Padding(0, spaceEdge), s.Gap(spaceGroup)).Children(func() {
			ui.Spacer()
			ui.Button(tr("取消")).OnClick(d.close)
			ui.PrimaryButton(tr("添加")).Disabled(func() bool {
				return strings.TrimSpace(d.path.Get()) == ""
			}).OnClick(d.add)
		})
	})
}

func (d *autobibDialog) viewScope() {
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(tr("范围")).Style(s.FontSize(12), s.Width(autobibLabelWidth))
		marginSelect(d.shown, d.labels).Style(s.FontSize(12), s.Grow(1)).Label(tr("范围")).OnChange(func() {
			d.scope = autobibScopeIndex(d.scopes, d.shown.Peek())
		})
	})
}

func (d *autobibDialog) viewFormat() {
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(tr("格式")).Style(s.FontSize(12), s.Width(autobibLabelWidth))
		ui.Segmented(d.format, "BibTeX", "BibLaTeX").Style(s.FontSize(12)).Label(tr("格式"))
	})
}

func (d *autobibDialog) viewFields() {
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(tr("字段")).Style(s.FontSize(12), s.Width(autobibLabelWidth))
		d.fields.selectBox().Style(s.FontSize(12), s.Grow(1))
		ui.Show(d.fields.byType, func() { ui.Button(tr("编辑…")).OnClick(d.a.openBibFields) })
	})
	ui.Show(d.fields.custom, func() {
		ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, 0, 0, autobibLabelWidth+spaceGroup)).Children(d.fields.grid)
	})
}

func (d *autobibDialog) viewFile() {
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(tr("文件")).Style(s.FontSize(12), s.Width(autobibLabelWidth))
		ui.TextInput(d.path).OnChange(func() {
			p := d.path.Peek()
			d.dup.Set(strings.TrimSpace(p) != "" && autobibState.pathTaken(p))
		}).Style(s.FontSize(12), s.Grow(1)).Label(tr("文件"))
		ui.Button(tr("选择…")).OnClick(d.pick)
	})
}
