//go:build mygo_v0_pending

package app

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/wordint"
)

type wordBibResult struct {
	entries []wordint.BibEditEntry
	ok      bool
}

type wordBibDialog struct {
	a   *App
	win *mygo.Window

	entries []wordint.BibEditEntry
	plain   []string
	sel     int
	loaded  int
	text    string
	list    ui.ListState
	keyed   bool

	done chan wordBibResult
	once sync.Once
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
	if d.text == d.plain[d.loaded] {
		e.Custom = ""
		return
	}
	e.Custom = d.text
}

func (d *wordBibDialog) pick(i int) {
	if i < 0 || i >= len(d.entries) || i == d.loaded {
		return
	}
	d.flush()
	d.loaded = i
	d.text = d.display(i)
}

func (d *wordBibDialog) custom(i int) bool {
	return i >= 0 && i < len(d.entries) && d.entries[i].Custom != ""
}

func (d *wordBibDialog) restore() {
	if d.loaded < 0 || d.loaded >= len(d.entries) {
		return
	}
	d.entries[d.loaded].Custom = ""
	d.text = d.plain[d.loaded]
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
	d := &wordBibDialog{
		a:       a,
		entries: append([]wordint.BibEditEntry(nil), entries...),
		sel:     0,
		loaded:  0,
		done:    make(chan wordBibResult, 1),
	}
	d.plain = make([]string, len(d.entries))
	for i, e := range d.entries {
		d.plain[i] = WordDlgStripRTF(e.Text)
	}
	d.text = d.display(0)
	if len(d.entries) == 0 {
		d.sel = -1
		d.loaded = -1
	}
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

func (d *wordBibDialog) view(c *ui.Context) {
	t := wordDlgApplyTheme(c, d.a)
	root := ui.Column(c).Fill().Background(t.Background).Focusable()
	root.Children(func() {
		wordDlgPageHeader(c, tr("编辑参考文献"), tr("改这里只影响 Word 里的文末列表，不改文库里的条目。"))
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Clip().Children(func() {
			d.viewList(c, t)
			ui.Box(c).Width(1).FillHeight().Background(settingsRuleColor(t))
			d.viewEdit(c, t)
		})
		ui.Box(c).FillWidth().Height(1).Background(settingsRuleColor(t))
		d.viewFoot(c, t)
	})
	if !d.keyed {
		d.keyed = true
		root.Focus()
	}
	if root.Shortcut(0, ui.KeyEscape) {
		d.cancel()
	}
}

func (d *wordBibDialog) viewList(c *ui.Context, t *ui.Theme) {
	m := margin(t)
	ui.Column(c).Width(272).Shrink(0).Background(t.Background).Clip().Children(func() {
		if len(d.entries) == 0 {
			return
		}
		d.list.Selected = &d.sel
		d.list.Key = func(i int) any { return d.entries[i].ID }
		d.list.SelectionColor = wordDlgRowSelBg(t)
		d.list.SelectionTextColor = t.Text
		d.list.KeepAccent = true
		list := ui.List(c, &d.list, len(d.entries), func(i int) {
			e := d.entries[i]
			ui.Column(c).Children(func() {
				ui.Row(c).Padding(10, 14).Gap(8).AlignItems(ui.Start).Children(func() {
					txt := ui.Text(c, d.plain[i]).FontSize(12.5).LineHeight(1.38).MaxLines(3).Grow(1).MinWidth(0)
					if e.Omitted {
						txt.TextColor(t.TextMuted).Strikethrough()
					} else {
						txt.TextColor(t.Text)
					}
					switch {
					case e.Omitted:
						wordDlgPill(c, tr("移除了"), m.FillStrong, t.TextMuted)
					case d.custom(i):
						wordDlgPill(c, tr("改过"), t.Warning.Alpha(0.14), t.Warning)
					}
				})
				if i < len(d.entries)-1 {
					ui.Box(c).FillWidth().Height(1).Background(settingsRuleColor(t))
				}
			})
		}).Grow(1)
		if list.Changed() {
			d.pick(d.sel)
		}
	})
}

func (d *wordBibDialog) viewEdit(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Grow(1).Background(t.Surface).Padding(16, 20).Gap(10).Children(func() {
		if d.loaded < 0 || d.loaded >= len(d.entries) {
			ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("没有可编辑的参考文献")).FontSize(13).TextColor(t.TextMuted)
			})
			return
		}
		e := &d.entries[d.loaded]
		ui.Row(c).FillWidth().AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, tr("这条在 Word 里显示成")).FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			omitLabel := tr("从列表移除")
			omitColor := t.Text
			if e.Omitted {
				omitLabel = tr("放回列表")
				omitColor = t.Accent
			}
			btn := ui.ButtonBase(c.Key("word-bib-toggle-omit")).Cursor(ui.CursorPointer).
				Padding(2, 6).Radius(4).Label(omitLabel)
			btn.Children(func() {
				ui.Text(c, omitLabel).FontSize(12).FontWeight(500).TextColor(omitColor).SingleLine()
			})
			if btn.Clicked() {
				e.Omitted = !e.Omitted
			}
		})
		area := ui.TextAreaBase(c.Key("word-bib-text"), &d.text).
			Font(settingsTitleFont).FontSize(13.5).LineHeight(1.5).Grow(1).Padding(12, 14).
			Background(t.Surface).TextColor(t.Text).Border(1.5, t.Accent).Radius(8).
			Label(tr("参考文献内容"))
		if area.Changed() {
			d.flush()
		}
		if d.custom(d.loaded) {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
				ui.Icon(c, icons.Get("pencil")).FontSize(12).TextColor(t.Warning).Shrink(0)
				ui.Text(c, tr("改过的这条不再跟着样式自动更新")).FontSize(12).TextColor(t.Warning).SingleLine()
				ui.Spacer(c)
				restore := ui.ButtonBase(c.Key("word-bib-restore")).Cursor(ui.CursorPointer).
					Padding(2, 6).Radius(4).Label(tr("还原"))
				restore.Children(func() {
					ui.Text(c, tr("还原")).FontSize(12).FontWeight(500).TextColor(t.Accent).SingleLine()
				})
				if restore.Clicked() {
					d.restore()
				}
			})
		}
	})
}

func (d *wordBibDialog) viewFoot(c *ui.Context, t *ui.Theme) {
	mod, omit := d.summaryCounts()
	summary := ""
	switch {
	case mod > 0 && omit > 0:
		summary = trf("改了 %d 条 · 移除了 %d 条", mod, omit)
	case mod > 0:
		summary = trf("改了 %d 条", mod)
	case omit > 0:
		summary = trf("移除了 %d 条", omit)
	case len(d.entries) > 0:
		summary = trf("共 %d 条参考文献", len(d.entries))
	}
	ui.Row(c).Height(52).Shrink(0).AlignItems(ui.Center).Padding(0, 22).Gap(8).Background(t.Background).Children(func() {
		if summary != "" {
			ui.Text(c, summary).FontSize(12).TextColor(t.TextMuted).SingleLine()
		}
		ui.Spacer(c)
		if ui.Button(c.Key("word-dlg-cancel"), tr("取消")).Clicked() {
			d.cancel()
		}
		if ui.PrimaryButton(c.Key("word-dlg-ok"), tr("更新到 Word")).Clicked() {
			d.ok()
		}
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
