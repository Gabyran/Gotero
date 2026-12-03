package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/wordint"
)

type wordBibResult struct {
	entries []wordint.BibEditEntry
	ok      bool
}

type wordBibDialog struct {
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
	d := &wordBibDialog{entries: append([]wordint.BibEditEntry(nil), entries...), sel: 0, loaded: 0, done: make(chan wordBibResult, 1)}
	d.plain = make([]string, len(d.entries))
	for i, e := range d.entries {
		d.plain[i] = WordDlgStripRTF(e.Text)
	}
	d.text = d.display(0)
	if len(d.entries) == 0 {
		d.sel = -1
		d.loaded = -1
	}
	d.win = a.wordDlgWindow("编辑参考文献", 680, 460, d.view)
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
	t := c.Theme()
	root := ui.Column(c).Fill().Background(t.Surface).Focusable()
	root.Children(func() {
		wordDlgHeader(c, "编辑参考文献")
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Clip().Children(func() {
			d.viewList(c, t)
			ui.Divider(c)
			d.viewEdit(c, t)
		})
		ui.Divider(c)
		d.viewFoot(c)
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
	ui.Column(c).Width(280).Shrink(0).Clip().Children(func() {
		d.list.Selected = &d.sel
		d.list.Key = func(i int) any { return d.entries[i].ID }
		list := ui.List(c, &d.list, len(d.entries), func(i int) {
			e := d.entries[i]
			bg := ui.Transparent
			if i == d.sel {
				bg = t.Selection
			}
			ui.Row(c).Height(44).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(bg).Children(func() {
				text := ui.Text(c, d.plain[i]).FontSize(12).Grow(1).SingleLine()
				if e.Omitted && i != d.sel {
					text.TextColor(t.TextMuted)
				}
				label := "移除"
				if e.Omitted {
					label = "放回"
				}
				if ui.Button(c.Key(fmt.Sprintf("word-bib-omit-%d", i)), label).FontSize(11).Clicked() {
					d.entries[i].Omitted = !d.entries[i].Omitted
				}
			})
		}).Grow(1)
		if list.Changed() {
			d.pick(d.sel)
		}
	})
}

func (d *wordBibDialog) viewEdit(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Grow(1).Padding(14, 16).Gap(8).Children(func() {
		ui.Text(c, "这条在 Word 里显示成").FontSize(12).TextColor(t.TextMuted)
		area := ui.TextAreaBase(c.Key("word-bib-text"), &d.text).FontSize(13).Grow(1).Padding(8, 10).
			Background(t.Background).Border(1, t.Accent).Radius(6).Label("参考文献内容")
		if area.Changed() {
			d.flush()
		}
		if d.custom(d.loaded) {
			ui.Text(c, "改过的内容不会再自动更新，点「还原」可以恢复").FontSize(11).TextColor(t.Warning).SingleLine()
		}
	})
}

func (d *wordBibDialog) viewFoot(c *ui.Context) {
	ui.Row(c).Height(52).Shrink(0).AlignItems(ui.Center).Padding(0, 20).Gap(8).Children(func() {
		if ui.Button(c.Key("word-bib-restore"), "还原").Clicked() {
			d.restore()
		}
		ui.Spacer(c)
		if ui.Button(c.Key("word-dlg-cancel"), "取消").Clicked() {
			d.cancel()
		}
		if ui.PrimaryButton(c.Key("word-dlg-ok"), "好").Clicked() {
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
	"atnid": true, "atnauthor": true, "field": true, "fldinst": true,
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
