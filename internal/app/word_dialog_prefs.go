package app

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
	styleQuery *ui.Signal[string]
	sel        *ui.Signal[string]

	locale      string
	localeShown *ui.Signal[string]
	noteSeg     *ui.Signal[int]
	auto        *ui.Signal[bool]
	bidiLinks   *ui.Signal[bool]

	done chan wordPrefsResult
	once sync.Once
}

type wordPrefsRow struct {
	id    string
	title string
	last  bool
}

func newWordPrefsDialog(a *App, cur wordint.DocPrefs, styles []wordPrefsStyle, styleID, locale string, bidiLinks bool) *wordPrefsDialog {
	d := &wordPrefsDialog{
		a:           a,
		prefs:       cur,
		styles:      styles,
		styleQuery:  ui.NewSignal(""),
		sel:         ui.NewSignal(""),
		locale:      locale,
		localeShown: ui.NewSignal(bibLocaleLabel(locale)),
		noteSeg:     ui.NewSignal(0),
		auto:        ui.NewSignal(!cur.DelayUpdates),
		bidiLinks:   ui.NewSignal(bidiLinks),
		done:        make(chan wordPrefsResult, 1),
	}
	if cur.NoteType == wordint.NoteEndnote {
		d.noteSeg.Set(1)
	}
	if len(styles) > 0 {
		id := styles[0].id
		for _, st := range styles {
			if st.id == styleID {
				id = st.id
				break
			}
		}
		d.sel.Set(id)
	}
	return d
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
	for _, st := range list {
		if st.Hidden {
			continue
		}
		out = append(out, wordPrefsStyle{id: st.ID, title: st.Title, class: st.Class})
	}
	return out
}

func (d *wordPrefsDialog) filteredRows() []wordPrefsRow {
	q := strings.ToLower(strings.TrimSpace(d.styleQuery.Get()))
	out := make([]wordPrefsRow, 0, len(d.styles))
	for _, st := range d.styles {
		if q == "" || strings.Contains(strings.ToLower(st.title), q) || strings.Contains(strings.ToLower(st.id), q) {
			out = append(out, wordPrefsRow{id: st.id, title: st.title})
		}
	}
	if len(out) > 0 {
		out[len(out)-1].last = true
	}
	return out
}

func (d *wordPrefsDialog) classOf(id string) string {
	for _, st := range d.styles {
		if st.id == id {
			return st.class
		}
	}
	return ""
}

func (d *wordPrefsDialog) result() wordint.DocPrefs {
	p := d.prefs
	id := d.sel.Peek()
	if id != "" {
		p.StyleID = id
	}
	if locale := bibLocaleID(d.localeShown.Peek()); locale != "" {
		d.locale = locale
	}
	p.Locale = d.locale
	want := wordint.NoteFootnote
	if d.noteSeg.Peek() == 1 {
		want = wordint.NoteEndnote
	}
	p.NoteType = WordDlgNoteType(d.classOf(id), want)
	p.DelayUpdates = !d.auto.Peek()
	p.BidirectionalLinks = d.bidiLinks.Peek()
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
	styles := a.wordPrefsStyles(ctx)
	id, defLocale := a.wordDefaultStyle()
	styleID := cur.StyleID
	if styleID == "" {
		styleID = id
	}
	locale := cur.Locale
	if locale == "" {
		locale = defLocale
	}
	if locale == "" {
		locale = "zh-CN"
	}
	d := newWordPrefsDialog(a, cur, styles, styleID, locale, bidiLinks)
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

func (d *wordPrefsDialog) view() {
	ui.Shortcut(0, ui.KeyEscape, d.cancel)
	ui.Shortcut(0, ui.KeyEnter, d.ok)
	ui.Column().Focusable().FocusRing(false).AutoFocus().
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		wordDlgPageHeader(tr("文档设置"), tr("只对这份 Word 文档生效。"))
		ui.Column().Style(s.Grow(1), s.Padding(spaceInset, spaceSection), s.Gap(spacePair)).Children(func() {
			d.viewFilter()
			d.viewStyles()
			d.viewOptionsCard()
		})
		wordDlgRule()
		d.viewFoot()
	})
}

var wordPrefsCard = s.Of(s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10))

var wordPrefsRowLook = s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(spacePair), s.Padding(spaceGroup, spaceInset), s.MinHeight(42))

func (d *wordPrefsDialog) viewFilter() {
	ui.SearchField(d.styleQuery).Placeholder(tr("筛选样式")).Label(tr("筛选样式")).
		Style(s.Width(s.Fill), s.Height(34), s.Radius(8), s.FontSize(13),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
}

func wordPrefsEmpty(label string) {
	ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(spaceInset)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
}

func (d *wordPrefsDialog) viewStyles() {
	rows := ui.NewMemoFunc(d.filteredRows, slices.Equal[[]wordPrefsRow])
	ui.Column().Style(wordPrefsCard, s.Grow(1), s.Overflow(s.Clip)).Children(func() {
		if len(d.styles) == 0 {
			wordPrefsEmpty(tr("没有装样式"))
			return
		}
		scrolled := false
		ui.DynamicOn(func() bool { return len(rows.Get()) == 0 }, func(empty bool) {
			if empty {
				wordPrefsEmpty(tr("没有匹配的样式"))
				return
			}
			list := ui.List(rows, func(r wordPrefsRow) string { return r.id }, func(r wordPrefsRow, _ ui.ListRow) {
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
					ui.Row().Style(s.Height(36), s.Padding(0, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
						ui.Text(r.title).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						ui.Show(func() bool { return d.sel.Get() == r.id }, func() {
							ui.Icon(icons.Get("check")).Style(s.FontSize(14), s.TextColor(s.Palette.Accent), s.NoShrink(true))
						})
					})
					if !r.last {
						wordDlgRule()
					}
				})
			}).Select(d.sel).SelectionColor(wordDlgRowSel).SelectionTextColor(s.Palette.Text).
				RowStyle(s.Radius(0)).RowLabel(func(r wordPrefsRow) string { return r.title })
			list.Style(s.Grow(1))
			if scrolled {
				return
			}
			scrolled = true
			for i, r := range rows.Peek() {
				if r.id == d.sel.Peek() {
					list.ScrollTo(i, 0)
					break
				}
			}
		})
	})
}

func wordPrefsSep() {
	wordDlgRule().Style(s.Width(s.Auto), s.Margin(0, 0))
}

func (d *wordPrefsDialog) viewOptionsCard() {
	ui.Column().Style(wordPrefsCard, s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		d.viewLocale()
		ui.Show(func() bool { return d.classOf(d.sel.Get()) == "note" }, func() {
			wordPrefsSep()
			d.viewNote()
		})
		wordPrefsSep()
		d.viewToggle(tr("自动更新引文"), tr("文档很长时关掉会快一些，改完再点 Refresh"), d.auto)
		wordPrefsSep()
		d.viewToggle(tr("引用双向链接"), tr("正文引文与文末参考文献可互相点击跳转，并自动链接 DOI"), d.bidiLinks)
	})
}

func (d *wordPrefsDialog) viewLocale() {
	ui.Row().Style(wordPrefsRowLook).Children(func() {
		ui.Text(tr("语言")).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.Grow(1))
		marginSelect(d.localeShown, wordPrefsLocaleLabels()).Label(tr("语言")).Style(s.FontSize(12.5), s.MinWidth(156))
	})
}

func (d *wordPrefsDialog) viewNote() {
	c := ui.Current()
	ui.Row().Style(wordPrefsRowLook).Children(func() {
		ui.Text(tr("引文显示为")).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.Grow(1))
		ui.Segmented(d.noteSeg, tr("脚注"), tr("尾注")).Label(tr("引文显示为")).
			Style(s.FontSize(12.5), s.Background(func() s.Color { return marginColor(c.Theme()) }))
	})
}

func (d *wordPrefsDialog) viewToggle(label, desc string, v *ui.Signal[bool]) {
	ui.Row().Style(wordPrefsRowLook, s.MinHeight(44)).Children(func() {
		ui.Column().OnClick(func() { v.Set(!v.Peek()) }).
			Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Cursor(s.CursorPointer)).Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.LineHeight(1.23), s.TextColor(s.Palette.Text))
			ui.Text(desc).Style(s.FontSize(11.5), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
		})
		ui.Switch(v, "").Label(label)
	})
}

func (d *wordPrefsDialog) viewFoot() {
	ui.Row().Style(s.Height(52), s.NoShrink(true), s.Align(s.Center), s.Padding(0, spaceSection), s.Gap(spaceGroup), s.Background(s.Palette.Background)).Children(func() {
		ui.Spacer()
		ui.Button(tr("取消")).OnClick(d.cancel)
		ui.PrimaryButton(tr("保存")).OnClick(d.ok)
	})
}
