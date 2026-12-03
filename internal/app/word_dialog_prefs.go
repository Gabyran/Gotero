package app

import (
	"context"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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
	win   *mygo.Window
	prefs wordint.DocPrefs

	styles   []wordPrefsStyle
	sel      int
	list     ui.ListState
	scrolled bool

	locale      string
	localeShown string
	noteType    int
	auto        bool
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
	d := &wordPrefsDialog{prefs: cur, noteType: cur.NoteType, auto: !cur.DelayUpdates, done: make(chan wordPrefsResult, 1)}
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
	d.win = a.wordDlgWindow("文档设置", 520, 520, d.view)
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
	t := c.Theme()
	root := ui.Column(c).Fill().Background(t.Surface).Focusable()
	root.Children(func() {
		wordDlgHeader(c, "文档设置")
		ui.Column(c).Grow(1).Padding(16, 20).Gap(14).Children(func() {
			d.viewStyles(c, t)
			d.viewLocale(c, t)
			if d.class() == "note" {
				d.viewNote(c, t)
			}
			ui.Row(c).Children(func() {
				ui.Checkbox(c, &d.auto, "自动更新引文").FontSize(12)
			})
		})
		ui.Divider(c)
		wordDlgFooter(c, d.cancel, d.ok)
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

func (d *wordPrefsDialog) viewStyles(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Grow(1).Gap(6).Children(func() {
		ui.Text(c, "引文样式").FontSize(12).TextColor(t.TextMuted)
		ui.Column(c).Grow(1).Border(1, t.Border).Radius(6).Clip().Children(func() {
			if len(d.styles) == 0 {
				ui.Row(c).Padding(10).Children(func() {
					ui.Text(c, "没有装样式").FontSize(12).TextColor(t.TextMuted)
				})
				return
			}
			d.list.Selected = &d.sel
			d.list.Key = func(i int) any { return d.styles[i].id }
			if !d.scrolled {
				d.scrolled = true
				d.list.ScrollIntoView(d.sel)
			}
			ui.List(c, &d.list, len(d.styles), func(i int) {
				s := d.styles[i]
				bg := ui.Transparent
				if i == d.sel {
					bg = t.Selection
				}
				ui.Row(c).Height(30).Padding(0, 10).AlignItems(ui.Center).Background(bg).Children(func() {
					ui.Text(c, s.title).FontSize(12).SingleLine()
				})
			}).Grow(1)
		})
	})
}

func (d *wordPrefsDialog) viewLocale(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, "语言").FontSize(12).TextColor(t.TextMuted).Width(84)
		ui.Select(c, &d.localeShown, wordPrefsLocaleLabels()).FontSize(12).Grow(1).Label("语言")
	})
}

func (d *wordPrefsDialog) viewNote(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, "显示为").FontSize(12).TextColor(t.TextMuted).Width(84)
		ui.Row(c).Gap(12).Children(func() {
			ui.Radio(c, &d.noteType, wordint.NoteFootnote, "脚注").FontSize(12)
			ui.Radio(c, &d.noteType, wordint.NoteEndnote, "尾注").FontSize(12)
		})
	})
}
