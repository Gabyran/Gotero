package app

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/wordint"
)

type wordBibResult struct {
	entries []wordint.BibEditEntry
	ok      bool
}

type wordBibRow struct {
	index   int
	text    string
	custom  bool
	omitted bool
	last    bool
}

type wordBibDialog struct {
	a   *App
	win *mygo.Window

	entries []wordint.BibEditEntry
	plain   []string
	sel     *ui.Signal[int]
	loaded  int
	text    *ui.Signal[string]
	rev     *ui.Signal[int]

	done chan wordBibResult
	once sync.Once
}

func newWordBibDialog(a *App, entries []wordint.BibEditEntry) *wordBibDialog {
	d := &wordBibDialog{
		a:       a,
		entries: append([]wordint.BibEditEntry(nil), entries...),
		plain:   make([]string, len(entries)),
		sel:     ui.NewSignal(0),
		text:    ui.NewSignal(""),
		rev:     ui.NewSignal(0),
		done:    make(chan wordBibResult, 1),
	}
	for i, e := range d.entries {
		d.plain[i] = WordDlgStripRTF(e.Text)
	}
	d.text.Set(d.display(0))
	if len(d.entries) == 0 {
		d.sel.Set(-1)
		d.loaded = -1
	}
	return d
}

func (d *wordBibDialog) display(i int) string {
	if i < 0 || i >= len(d.entries) {
		return ""
	}
	if c := d.entries[i].Custom; c != "" {
		return c
	}
	return d.plain[i]
}

func (d *wordBibDialog) flush() {
	if d.loaded < 0 || d.loaded >= len(d.entries) {
		return
	}
	e := &d.entries[d.loaded]
	if text := d.text.Peek(); text != d.plain[d.loaded] {
		e.Custom = text
		return
	}
	e.Custom = ""
}

func (d *wordBibDialog) pick(i int) {
	if i < 0 || i >= len(d.entries) || i == d.loaded {
		return
	}
	d.flush()
	d.loaded = i
	d.text.Set(d.display(i))
	bumpRev(d.rev)
}

func (d *wordBibDialog) custom(i int) bool {
	return i >= 0 && i < len(d.entries) && d.entries[i].Custom != ""
}

func (d *wordBibDialog) restore() {
	if d.loaded < 0 || d.loaded >= len(d.entries) {
		return
	}
	d.entries[d.loaded].Custom = ""
	d.text.Set(d.plain[d.loaded])
	bumpRev(d.rev)
}

func (d *wordBibDialog) toggleOmit() {
	if d.loaded < 0 || d.loaded >= len(d.entries) {
		return
	}
	d.entries[d.loaded].Omitted = !d.entries[d.loaded].Omitted
	bumpRev(d.rev)
}

func (d *wordBibDialog) omitted() bool {
	d.rev.Get()
	return d.loaded >= 0 && d.loaded < len(d.entries) && d.entries[d.loaded].Omitted
}

func (d *wordBibDialog) rows() []wordBibRow {
	d.rev.Get()
	rows := make([]wordBibRow, len(d.entries))
	for i, e := range d.entries {
		rows[i] = wordBibRow{index: i, text: d.plain[i], custom: d.custom(i), omitted: e.Omitted, last: i == len(d.entries)-1}
	}
	return rows
}

func (d *wordBibDialog) summaryCounts() (modified, omitted int) {
	for i, e := range d.entries {
		if e.Omitted {
			omitted++
		}
		if d.custom(i) {
			modified++
		}
	}
	return modified, omitted
}

func (d *wordBibDialog) summary() string {
	d.rev.Get()
	mod, omit := d.summaryCounts()
	switch {
	case mod > 0 && omit > 0:
		return trf("改了 %d 条 · 移除了 %d 条", mod, omit)
	case mod > 0:
		return trf("改了 %d 条", mod)
	case omit > 0:
		return trf("移除了 %d 条", omit)
	case len(d.entries) > 0:
		return trf("共 %d 条参考文献", len(d.entries))
	}
	return ""
}

func (d *wordBibDialog) settle(r wordBibResult, closeWin bool) {
	first := false
	d.once.Do(func() {
		first = true
		d.done <- r
	})
	if first && closeWin && d.win != nil {
		d.win.Close()
	}
}

func (d *wordBibDialog) cancel() {
	d.settle(wordBibResult{entries: d.entries}, true)
}

func (d *wordBibDialog) ok() {
	d.flush()
	d.settle(wordBibResult{entries: d.entries, ok: true}, true)
}

func (a *App) wordBibRun(ctx context.Context, entries []wordint.BibEditEntry) ([]wordint.BibEditEntry, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	d := newWordBibDialog(a, entries)
	d.win = a.wordDlgWindow(tr("编辑参考文献"), 680, 460, d.view)
	d.win.OnClosed(func() { d.settle(wordBibResult{entries: entries}, false) })
	a.wordDlgShow(d.win)
	select {
	case r := <-d.done:
		return r.entries, r.ok, nil
	case <-ctx.Done():
		d.win.Close()
		return nil, false, ctx.Err()
	}
}

func (d *wordBibDialog) view() {
	c := ui.Current()
	ui.Watch(d.sel.Get, func(i, _ int) { d.pick(i) })
	ui.Shortcut(0, ui.KeyEscape, d.cancel)
	ui.Column().Focusable().FocusRing(false).AutoFocus().
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		wordDlgPageHeader(tr("编辑参考文献"), tr("改这里只影响 Word 里的文末列表，不改文库里的条目。"))
		ui.Row().Style(s.Grow(1), s.Align(s.Stretch), s.Overflow(s.Clip)).Children(func() {
			d.viewList()
			ui.Box().Style(s.Width(1), s.NoShrink(true), s.Background(func() s.Color { return settingsRuleColor(c.Theme()) }))
			d.viewEdit()
		})
		wordDlgRule()
		d.viewFoot()
	})
}

func (d *wordBibDialog) viewList() {
	c := ui.Current()
	ui.Column().Style(s.Width(272), s.NoShrink(true), s.Background(s.Palette.Background), s.Overflow(s.Clip)).Children(func() {
		if len(d.entries) == 0 {
			return
		}
		ui.List(d.rows, func(r wordBibRow) int { return r.index }, func(r wordBibRow, _ ui.ListRow) {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				ui.Row().Style(s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
					txt := ui.Text(r.text).Style(s.FontSize(12.5), s.LineHeight(1.38), s.MaxLines(3), s.Grow(1), s.MinWidth(0))
					if r.omitted {
						txt.Style(s.TextColor(s.Palette.TextMuted), s.Strikethrough(true))
					}
					switch {
					case r.omitted:
						wordDlgPill(tr("移除了"),
							s.Background(func() s.Color { return margin(c.Theme()).FillStrong }),
							s.TextColor(s.Palette.TextMuted))
					case r.custom:
						wordDlgPill(tr("改过"), s.Background(s.Palette.Warning.Alpha(0.14)), s.TextColor(s.Palette.Warning))
					}
				})
				if !r.last {
					wordDlgRule()
				}
			})
		}).Select(d.sel).SelectionColor(wordDlgRowSel).SelectionTextColor(s.Palette.Text).
			RowStyle(s.Radius(0)).RowLabel(func(r wordBibRow) string { return r.text }).Style(s.Grow(1))
	})
}

func (d *wordBibDialog) viewEdit() {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Background(s.Palette.Surface), s.Padding(spaceInset, spaceEdge), s.Gap(spacePair)).Children(func() {
		if d.loaded < 0 {
			ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
				ui.Text(tr("没有可编辑的参考文献")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			})
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(tr("这条在 Word 里显示成")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			label := func() string {
				if d.omitted() {
					return tr("放回列表")
				}
				return tr("从列表移除")
			}
			ui.ButtonBase().Label(label).OnClick(d.toggleOmit).
				Style(s.Cursor(s.CursorPointer), s.Padding(spaceHair, spaceGroup), s.Radius(4)).Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.SingleLine(true), s.Dynamic(func() s.Attr {
					if d.omitted() {
						return s.TextColor(s.Palette.Accent)
					}
					return s.TextColor(s.Palette.Text)
				}))
			})
		})
		ui.TextAreaBase(d.text).
			OnChange(func() {
				d.flush()
				bumpRev(d.rev)
			}).
			Label(tr("参考文献内容")).
			Style(s.Font(settingsTitleFont), s.FontSize(13.5), s.LineHeight(1.5), s.Grow(1), s.Padding(spacePair, spaceInset),
				s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text),
				s.BorderWidth(1.5), s.BorderColor(s.Palette.Accent), s.Radius(8))
		ui.Show(func() bool {
			d.rev.Get()
			return d.custom(d.loaded)
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.NoShrink(true)).Children(func() {
				ui.Icon(icons.Get("pencil")).Style(s.FontSize(12), s.TextColor(s.Palette.Warning), s.NoShrink(true))
				ui.Text(tr("改过的这条不再跟着样式自动更新")).Style(s.FontSize(12), s.TextColor(s.Palette.Warning), s.SingleLine(true))
				ui.Spacer()
				ui.ButtonBase().Label(tr("还原")).OnClick(d.restore).
					Style(s.Cursor(s.CursorPointer), s.Padding(spaceHair, spaceGroup), s.Radius(4)).Children(func() {
					ui.Text(tr("还原")).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Accent), s.SingleLine(true))
				})
			})
		})
	})
}

func (d *wordBibDialog) viewFoot() {
	ui.Row().Style(s.Height(52), s.NoShrink(true), s.Align(s.Center), s.Padding(0, spaceSection), s.Gap(spaceGroup), s.Background(s.Palette.Background)).Children(func() {
		ui.Text(d.summary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		ui.Spacer()
		ui.Button(tr("取消")).OnClick(d.cancel)
		ui.PrimaryButton(tr("更新到 Word")).OnClick(d.ok)
	})
}

func WordDlgStripRTF(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '{':
			if n, skip := wordDlgRTFSkipGroup(s[i:]); skip {
				i += n
				continue
			}
			i++
		case c == '}':
			i++
		case c != '\\':
			b.WriteByte(c)
			i++
		default:
			i++
			if i >= len(s) {
				break
			}
			switch ch := s[i]; {
			case ch == '\\' || ch == '{' || ch == '}':
				b.WriteByte(ch)
				i++
			case ch == '\'':
				if i+2 < len(s) {
					if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
						b.WriteRune(rune(v))
					}
				}
				i += 3
			case wordDlgLetter(ch):
				j := i
				for j < len(s) && wordDlgLetter(s[j]) {
					j++
				}
				word := s[i:j]
				k := j
				for k < len(s) && (s[k] == '-' || (s[k] >= '0' && s[k] <= '9')) {
					k++
				}
				switch word {
				case "par", "line":
					b.WriteByte('\n')
				case "u":
					if n, err := strconv.Atoi(s[j:k]); err == nil {
						b.WriteRune(rune(n))
						if k < len(s) {
							k++
						}
					}
				}
				if k < len(s) && s[k] == ' ' {
					k++
				}
				i = k
			default:
				i++
			}
		}
	}
	return strings.TrimSpace(b.String())
}

var wordDlgRTFDestinations = map[string]bool{
	"fonttbl": true, "colortbl": true, "stylesheet": true, "info": true, "pict": true,
	"object": true, "header": true, "headerl": true, "headerr": true, "footer": true,
	"footerl": true, "footerr": true, "footnote": true, "annotation": true,
	"atnid": true, "atnauthor": true, "fldinst": true,
	"listtable": true, "listoverridetable": true, "generator": true,
	"themedata": true, "colorschememapping": true, "latentstyles": true,
	"datastore": true, "xmlnstbl": true, "filetbl": true, "revtbl": true,
	"rsidtbl": true, "pgdsctbl": true, "mmathPr": true,
}

func wordDlgRTFSkipGroup(s string) (int, bool) {
	if len(s) < 3 || s[0] != '{' || s[1] != '\\' {
		return 0, false
	}
	if s[2] != '*' {
		j := 2
		for j < len(s) && wordDlgLetter(s[j]) {
			j++
		}
		if !wordDlgRTFDestinations[s[2:j]] {
			return 0, false
		}
	}
	depth := 0
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			if depth == 0 {
				return i + 1, true
			}
			depth--
		}
	}
	return len(s), true
}

func wordDlgLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
