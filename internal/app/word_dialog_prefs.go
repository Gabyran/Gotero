//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/wordint"
)

type wordPrefsStyle struct {
	id    string
	title string
	class string
}

type wordPrefsResult struct {
	prefs wordint.DocPrefs
	ok    bool
}

type wordPrefsDialog struct {
	a     *App
	win   *mygo.Window
	prefs wordint.DocPrefs

	styles     []wordPrefsStyle
	styleQuery string
	sel        int
	list       ui.ListState
	scrolled   bool

	locale      string
	localeShown string
	noteType    int
	auto        bool
	bidiLinks   bool
	keyed       bool

	done chan wordPrefsResult
	once sync.Once
}

func WordDlgNoteType(class string, want int) int {
	if class != "note" {
		return wordint.NoteNone
	}
	if want == wordint.NoteEndnote {
		return wordint.NoteEndnote
	}
	return wordint.NoteFootnote
}

func wordPrefsLocaleLabels() []string {
	out := make([]string, 0, len(createBibLocales))
	for _, l := range createBibLocales {
		out = append(out, l.label)
	}
	return out
}

func (a *App) wordPrefsStyles(ctx context.Context) []wordPrefsStyle {
	if err := a.seedStyles(); err != nil {
		return nil
	}
	list, err := a.st.List(ctx)
	if err != nil {
		return nil
	}
	out := make([]wordPrefsStyle, 0, len(list))
	for _, s := range list {
		if s.Hidden {
			continue
		}
		out = append(out, wordPrefsStyle{id: s.ID, title: s.Title, class: s.Class})
	}
	return out
}

func (d *wordPrefsDialog) filteredStyleIndices() []int {
	q := strings.ToLower(strings.TrimSpace(d.styleQuery))
	out := make([]int, 0, len(d.styles))
	for i, s := range d.styles {
		if q == "" || strings.Contains(strings.ToLower(s.title), q) || strings.Contains(strings.ToLower(s.id), q) {
			out = append(out, i)
		}
	}
	return out
}

func (d *wordPrefsDialog) class() string {
	if d.sel < 0 || d.sel >= len(d.styles) {
		return ""
	}
	return d.styles[d.sel].class
}

func (d *wordPrefsDialog) styleID() string {
	if d.sel < 0 || d.sel >= len(d.styles) {
		return ""
	}
	return d.styles[d.sel].id
}

func (d *wordPrefsDialog) result() wordint.DocPrefs {
	p := d.prefs
	if id := d.styleID(); id != "" {
		p.StyleID = id
	}
	if id := bibLocaleID(d.localeShown); id != "" {
		d.locale = id
	}
	p.Locale = d.locale
	p.NoteType = WordDlgNoteType(d.class(), d.noteType)
	p.DelayUpdates = !d.auto
	p.BidirectionalLinks = d.bidiLinks
	if p.FieldType == "" {
		p.FieldType = wordint.FieldTypeField
	}
	return p
}

func (d *wordPrefsDialog) settle(r wordPrefsResult, closeWin bool) {
	first := false
	d.once.Do(func() {
		first = true
		d.done <- r
	})
	if first && closeWin && d.win != nil {
		d.win.Close()
	}
}

func (d *wordPrefsDialog) cancel() {
	d.settle(wordPrefsResult{prefs: d.prefs}, true)
}

func (d *wordPrefsDialog) ok() {
	d.settle(wordPrefsResult{prefs: d.result(), ok: true}, true)
}

func (a *App) wordPrefsRun(ctx context.Context, cur wordint.DocPrefs, first bool) (wordint.DocPrefs, bool, error) {
	if err := ctx.Err(); err != nil {
		return cur, false, err
	}
	bidiLinks := cur.BidirectionalLinks
	if first {
		bidiLinks = true
	}
	d := &wordPrefsDialog{
		a:         a,
		prefs:     cur,
		noteType:  cur.NoteType,
		auto:      !cur.DelayUpdates,
		bidiLinks: bidiLinks,
		done:      make(chan wordPrefsResult, 1),
	}
	d.styles = a.wordPrefsStyles(ctx)
	id, locale := a.wordDefaultStyle()
	styleID := cur.StyleID
	if styleID == "" {
		styleID = id
	}
	d.sel = 0
	for i, s := range d.styles {
		if s.id == styleID {
			d.sel = i
			break
		}
	}
	if len(d.styles) == 0 {
		d.sel = -1
	}
	d.locale = cur.Locale
	if d.locale == "" {
		d.locale = locale
	}
	if d.locale == "" {
		d.locale = "zh-CN"
	}
	d.localeShown = bibLocaleLabel(d.locale)
	d.win = a.wordDlgWindow(tr("文档设置"), 520, 570, d.view)
	d.win.OnClosed(func() { d.settle(wordPrefsResult{prefs: cur}, false) })
	a.wordDlgShow(d.win)
	select {
	case r := <-d.done:
		return r.prefs, r.ok, nil
	case <-ctx.Done():
		d.win.Close()
		return cur, false, ctx.Err()
	}
}

func (d *wordPrefsDialog) view(c *ui.Context) {
	t := wordDlgApplyTheme(c, d.a)
	root := ui.Column(c).Fill().Background(t.Background).Focusable()
	root.Children(func() {
		wordDlgPageHeader(c, tr("文档设置"), tr("只对这份 Word 文档生效。"))
		ui.Column(c).Grow(1).Padding(14, 22).Gap(12).Children(func() {
			d.viewFilter(c, t)
			d.viewStyles(c, t)
			d.viewOptionsCard(c, t)
		})
		ui.Box(c).FillWidth().Height(1).Background(settingsRuleColor(t))
		d.viewFoot(c, t)
	})
	if !d.keyed {
		d.keyed = true
		root.Focus()
	}
	switch {
	case root.Shortcut(0, ui.KeyEscape):
		d.cancel()
	case root.Shortcut(0, ui.KeyEnter):
		d.ok()
	}
}

func (d *wordPrefsDialog) viewFilter(c *ui.Context, t *ui.Theme) {
	ui.SearchField(c.Key("word-prefs-filter"), &d.styleQuery).
		FillWidth().Height(34).Radius(8).FontSize(13).
		Background(t.Surface).Border(1, t.Border).
		Placeholder(tr("筛选样式")).Label(tr("筛选样式"))
}

func (d *wordPrefsDialog) viewStyles(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Grow(1).Background(t.Surface).Border(1, t.Border).Radius(10).Clip().Children(func() {
		if len(d.styles) == 0 {
			ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Padding(16).Children(func() {
				ui.Text(c, tr("没有装样式")).FontSize(12).TextColor(t.TextMuted)
			})
			return
		}
		filtered := d.filteredStyleIndices()
		if len(filtered) == 0 {
			ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Padding(16).Children(func() {
				ui.Text(c, tr("没有匹配的样式")).FontSize(12).TextColor(t.TextMuted)
			})
			return
		}
		filteredSel := -1
		for i, idx := range filtered {
			if idx == d.sel {
				filteredSel = i
				break
			}
		}
		d.list.Selected = &filteredSel
		d.list.Key = func(i int) any { return d.styles[filtered[i]].id }
		d.list.SelectionColor = wordDlgRowSelBg(t)
		d.list.SelectionTextColor = t.Text
		d.list.KeepAccent = true
		if !d.scrolled && filteredSel >= 0 {
			d.scrolled = true
			d.list.ScrollIntoView(filteredSel)
		}
		list := ui.List(c, &d.list, len(filtered), func(i int) {
			idx := filtered[i]
			s := d.styles[idx]
			selected := idx == d.sel
			ui.Column(c).Children(func() {
				ui.Row(c).Height(36).Padding(0, 14).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, s.title).FontSize(13).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
					if selected {
						ui.Icon(c, icons.Get("check")).FontSize(14).TextColor(t.Accent).Shrink(0)
					}
				})
				if i < len(filtered)-1 {
					ui.Box(c).FillWidth().Height(1).Background(settingsRuleColor(t))
				}
			})
		}).Grow(1)
		if list.Changed() && filteredSel >= 0 && filteredSel < len(filtered) {
			d.sel = filtered[filteredSel]
		}
	})
}

func (d *wordPrefsDialog) viewOptionsCard(c *ui.Context, t *ui.Theme) {
	ui.Column(c).FillWidth().Background(t.Surface).Border(1, t.Border).Radius(10).Shrink(0).Children(func() {
		d.viewLocale(c, t)
		if d.class() == "note" {
			ui.Box(c).FillWidth().Height(1).Margin(0, 1).Background(settingsRuleColor(t))
			d.viewNote(c, t)
		}
		ui.Box(c).FillWidth().Height(1).Margin(0, 1).Background(settingsRuleColor(t))
		d.viewAuto(c, t)
		ui.Box(c).FillWidth().Height(1).Margin(0, 1).Background(settingsRuleColor(t))
		d.viewBidiLinks(c, t)
	})
}

func (d *wordPrefsDialog) viewLocale(c *ui.Context, t *ui.Theme) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(42).Children(func() {
		ui.Text(c, tr("语言")).FontSize(13).TextColor(t.Text).Grow(1)
		marginSelect(c.Key("word-prefs-locale"), &d.localeShown, wordPrefsLocaleLabels()).
			FontSize(12.5).MinWidth(156).Label(tr("语言"))
	})
}

func (d *wordPrefsDialog) viewNote(c *ui.Context, t *ui.Theme) {
	seg := 0
	if d.noteType == wordint.NoteEndnote {
		seg = 1
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(42).Children(func() {
		ui.Text(c, tr("引文显示为")).FontSize(13).TextColor(t.Text).Grow(1)
		if ui.Segmented(c.Key("word-prefs-notetype"), &seg, tr("脚注"), tr("尾注")).
			FontSize(12.5).Background(marginColor(t)).Label(tr("引文显示为")).Changed() {
			if seg == 1 {
				d.noteType = wordint.NoteEndnote
			} else {
				d.noteType = wordint.NoteFootnote
			}
		}
	})
}

func (d *wordPrefsDialog) viewAuto(c *ui.Context, t *ui.Theme) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(44).Children(func() {
		txt := ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0)
		txt.Children(func() {
			ui.Text(c, tr("自动更新引文")).FontSize(13).LineHeight(1.23).TextColor(t.Text)
			ui.Text(c, tr("文档很长时关掉会快一些，改完再点 Refresh")).FontSize(11.5).LineHeight(1.4).TextColor(t.TextMuted)
		})
		if txt.Cursor(ui.CursorPointer).Clicked() {
			d.auto = !d.auto
		}
		ui.Switch(c.Key("word-prefs-auto"), &d.auto).Label(tr("自动更新引文"))
	})
}

func (d *wordPrefsDialog) viewBidiLinks(c *ui.Context, t *ui.Theme) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(44).Children(func() {
		txt := ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0)
		txt.Children(func() {
			ui.Text(c, tr("引用双向链接")).FontSize(13).LineHeight(1.23).TextColor(t.Text)
			ui.Text(c, tr("正文引文与文末参考文献可互相点击跳转，并自动链接 DOI")).FontSize(11.5).LineHeight(1.4).TextColor(t.TextMuted)
		})
		if txt.Cursor(ui.CursorPointer).Clicked() {
			d.bidiLinks = !d.bidiLinks
		}
		ui.Switch(c.Key("word-prefs-bidilinks"), &d.bidiLinks).Label(tr("引用双向链接"))
	})
}

func (d *wordPrefsDialog) viewFoot(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Height(52).Shrink(0).AlignItems(ui.Center).Padding(0, 22).Gap(8).Background(t.Background).Children(func() {
		ui.Spacer(c)
		if ui.Button(c.Key("word-dlg-cancel"), tr("取消")).Clicked() {
			d.cancel()
		}
		if ui.PrimaryButton(c.Key("word-dlg-ok"), tr("保存")).Clicked() {
			d.ok()
		}
	})
}
