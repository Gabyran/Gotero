//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/wordint"
)

const (
	wordDlgSearchDelay = 150 * time.Millisecond
	wordDlgResultLimit = 30
	wordDlgScanLimit   = 400
)

var wordCiteEmptySVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="m13.5 8.5-5 5"/><path d="m8.5 8.5 5 5"/><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>`))

type wordCiteRow struct {
	id        int64
	title     string
	creators  string
	year      string
	container string
}

type wordCiteResult struct {
	items []wordint.CitationDialogItem
	ok    bool
}

type wordCiteDialog struct {
	a   *App
	win *mygo.Window

	items   []wordint.CitationDialogItem
	active  int
	editing bool

	input  string
	rows   []wordCiteRow
	sel    int
	list   ui.ListState
	recent int64
	seq    atomic.Int64
	focus  bool

	editLabel    string
	editLocator  string
	editPrefix   string
	editSuffix   string
	editSuppress bool

	done chan wordCiteResult
	once sync.Once
}

var wordDlgLocatorTypes = []struct{ id, title string }{
	{"page", "页"},
	{"chapter", "章"},
	{"section", "节"},
	{"volume", "卷"},
}

var wordDlgLocatorAbbrs = map[string]string{"page": "p.", "chapter": "chap.", "section": "sec.", "volume": "vol."}

func WordDlgLocatorTitles() []string {
	out := make([]string, 0, len(wordDlgLocatorTypes))
	for _, l := range wordDlgLocatorTypes {
		out = append(out, l.title)
	}
	return out
}

func WordDlgLocatorTitle(id string) string {
	for _, l := range wordDlgLocatorTypes {
		if l.id == id {
			return l.title
		}
	}
	return wordDlgLocatorTypes[0].title
}

func WordDlgLocatorFromTitle(title string) string {
	for _, l := range wordDlgLocatorTypes {
		if l.title == title {
			return l.id
		}
	}
	return wordDlgLocatorTypes[0].id
}

func WordDlgBubbleText(it wordint.CitationDialogItem) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(it.Creators))
	if y := strings.TrimSpace(it.Year); y != "" {
		if b.Len() > 0 {
			b.WriteString(", ")
		}
		b.WriteString(y)
	}
	if loc := strings.TrimSpace(it.Locator); loc != "" {
		if b.Len() > 0 {
			b.WriteString(", ")
		}
		if abbr := wordDlgLocatorAbbr(it.Label); abbr != "" {
			b.WriteString(abbr)
			b.WriteString(" ")
		}
		b.WriteString(loc)
	}
	return b.String()
}

func wordDlgLocatorAbbr(label string) string {
	if label == "" {
		label = "page"
	}
	return wordDlgLocatorAbbrs[label]
}

func WordDlgAddItem(items []wordint.CitationDialogItem, add wordint.CitationDialogItem) ([]wordint.CitationDialogItem, int, bool) {
	for i, it := range items {
		if it.Ref == add.Ref && it.ItemID == add.ItemID && it.Locator == add.Locator && it.Label == add.Label &&
			it.Prefix == add.Prefix && it.Suffix == add.Suffix && it.SuppressAuthor == add.SuppressAuthor {
			return items, i, false
		}
	}
	return append(items, add), len(items), true
}

func WordDlgMergeCiteRows(base, add []wordCiteRow, limit int) []wordCiteRow {
	out := make([]wordCiteRow, 0, len(base)+len(add))
	seen := map[int64]bool{}
	for _, list := range [][]wordCiteRow{base, add} {
		for _, r := range list {
			if seen[r.id] {
				continue
			}
			seen[r.id] = true
			out = append(out, r)
			if limit > 0 && len(out) >= limit {
				return out
			}
		}
	}
	return out
}

func WordDlgCiteYear(date string) string {
	date = strings.TrimSpace(date)
	if len(date) < 4 {
		return ""
	}
	for _, c := range date[:4] {
		if c < '0' || c > '9' {
			return ""
		}
	}
	if date[:4] == "0000" {
		return ""
	}
	return date[:4]
}

func WordDlgCiteSubtitle(r wordCiteRow) string {
	parts := make([]string, 0, 3)
	for _, s := range []string{r.creators, r.year, r.container} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " · ")
}

func wordCiteContainer(d *store.Detail) string {
	for _, name := range []string{"publicationTitle", "bookTitle", "proceedingsTitle", "websiteTitle", "publisher"} {
		for _, f := range d.Fields {
			if f.Name == name {
				if v := strings.TrimSpace(f.Value); v != "" {
					return v
				}
			}
		}
	}
	return ""
}

func (a *App) wordCiteRows(ids []int64, limit int) []wordCiteRow {
	if len(ids) > wordDlgScanLimit {
		ids = ids[:wordDlgScanLimit]
	}
	rows, err := a.st.RowsByIDs(ids, "title", false)
	if err != nil {
		return nil
	}
	out := make([]wordCiteRow, 0, len(rows))
	for _, r := range rows {
		switch r.Type {
		case "note", "attachment", "annotation":
			continue
		}
		row := wordCiteRow{id: r.ID, title: r.Title, year: WordDlgCiteYear(r.Date)}
		if d, err := a.st.Detail(r.ID); err == nil {
			if d.ParentTitle != "" {
				continue
			}
			row.creators = creatorSummary(d.Creators)
			row.container = wordCiteContainer(d)
		}
		out = append(out, row)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return WordDlgMergeCiteRows(nil, out, limit)
}

func (a *App) wordCiteSearch(q string) []wordCiteRow {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	res, err := a.st.Find(store.QuickConditions(store.ModeTitleCreatorYear, q), store.FindOptions{})
	if err != nil || len(res.Top) == 0 {
		return nil
	}
	return a.wordCiteRows(res.Top, wordDlgResultLimit)
}

func (a *App) wordCiteRecent(id int64) []wordCiteRow {
	if id == 0 {
		return nil
	}
	return a.wordCiteRows([]int64{id}, 1)
}

func (a *App) wordCiteRun(ctx context.Context, req wordint.CitationDialogRequest) ([]wordint.CitationDialogItem, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	d := &wordCiteDialog{
		a:     a,
		items: append([]wordint.CitationDialogItem(nil), req.Items...),
		sel:   -1,
		focus: true,
		done:  make(chan wordCiteResult, 1),
	}
	d.active = len(d.items) - 1
	a.runOnMain(func() { d.recent = a.selID })
	if len(d.items) == 0 {
		d.rows = a.wordCiteRecent(d.recent)
		if len(d.rows) > 0 {
			d.sel = 0
		}
	}
	d.win = a.wordDlgWindow(tr("插入引文"), 640, 400, d.view)
	d.win.OnClosed(func() { d.settle(wordCiteResult{}, false) })
	a.wordDlgShow(d.win)
	select {
	case r := <-d.done:
		return r.items, r.ok, nil
	case <-ctx.Done():
		d.win.Close()
		return nil, false, ctx.Err()
	}
}

func (d *wordCiteDialog) settle(r wordCiteResult, closeWin bool) {
	first := false
	d.once.Do(func() {
		first = true
		d.done <- r
	})
	if first && closeWin && d.win != nil {
		d.win.Close()
	}
}

func (d *wordCiteDialog) post(f func()) {
	if d.win != nil {
		d.win.Update(f)
	}
}

func (d *wordCiteDialog) reload(delay bool) {
	seq := d.seq.Add(1)
	q := strings.TrimSpace(d.input)
	recent := d.recent
	a := d.a
	a.bg(func() {
		if delay {
			time.Sleep(wordDlgSearchDelay)
		}
		if d.seq.Load() != seq {
			return
		}
		var rows []wordCiteRow
		if q == "" {
			rows = a.wordCiteRecent(recent)
		} else {
			rows = a.wordCiteSearch(q)
		}
		d.post(func() {
			if d.seq.Load() != seq {
				return
			}
			d.rows = rows
			d.sel = -1
			if len(rows) > 0 {
				d.sel = 0
			}
		})
	})
}

func (d *wordCiteDialog) enter() {
	if strings.TrimSpace(d.input) != "" {
		d.addSel()
		return
	}
	if len(d.items) > 0 {
		d.settle(wordCiteResult{items: append([]wordint.CitationDialogItem(nil), d.items...), ok: true}, true)
	}
}

func (d *wordCiteDialog) addSel() {
	if d.sel < 0 || d.sel >= len(d.rows) {
		return
	}
	r := d.rows[d.sel]
	it := wordint.CitationDialogItem{ItemID: r.id, Title: r.title, Creators: r.creators, Year: r.year, Container: r.container}
	items, index, _ := WordDlgAddItem(d.items, it)
	d.items = items
	d.active = index
	d.editLabel = WordDlgLocatorTitle(it.Label)
	d.input = ""
	d.focus = true
	d.reload(false)
}

func (d *wordCiteDialog) move(delta int) {
	if len(d.rows) == 0 {
		return
	}
	i := d.sel + delta
	if i < 0 {
		i = 0
	}
	if i >= len(d.rows) {
		i = len(d.rows) - 1
	}
	d.sel = i
	d.list.ScrollIntoView(i)
}

func (d *wordCiteDialog) backspace() {
	if strings.TrimSpace(d.input) != "" || len(d.items) == 0 {
		return
	}
	d.items = d.items[:len(d.items)-1]
	if d.active >= len(d.items) {
		d.active = len(d.items) - 1
	}
}

func (d *wordCiteDialog) textKey(k ui.TextKey) bool {
	switch k.Key {
	case ui.KeyEnter:
		if k.Mods != 0 {
			return false
		}
		if strings.TrimSpace(k.Text()) != "" {
			d.addSel()
			k.SetText("")
			d.input = ""
			return true
		}
		d.enter()
		return true
	case ui.KeyUp:
		if k.Mods == 0 {
			d.move(-1)
			return true
		}
	case ui.KeyDown:
		if k.Mods == 0 {
			d.move(1)
			return true
		}
	case ui.KeyBackspace:
		if k.Mods == 0 && k.Text() == "" {
			d.backspace()
			return true
		}
	}
	return false
}

func (d *wordCiteDialog) cancel() {
	d.settle(wordCiteResult{}, true)
}

func (d *wordCiteDialog) openEdit(i int) {
	it := d.items[i]
	d.active = i
	d.editing = true
	d.editLabel = WordDlgLocatorTitle(it.Label)
	d.editLocator = it.Locator
	d.editPrefix = it.Prefix
	d.editSuffix = it.Suffix
	d.editSuppress = it.SuppressAuthor
}

func (d *wordCiteDialog) view(c *ui.Context) {
	t := wordDlgApplyTheme(c, d.a)
	root := ui.Column(c).Fill().Background(t.Background).Padding(26, 18, 18, 18)
	root.Children(func() {
		card := ui.Column(c).Fill().Background(t.Surface).Border(1, t.Border).Radius(10).Clip()
		if !t.Dark {
			card.Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, 0.06))
		}
		card.Children(func() {
			d.viewTop(c, t)
			d.viewRows(c, t)
			d.viewFoot(c, t)
		})
	})
	if root.Shortcut(0, ui.KeyEscape) {
		d.cancel()
	}
}

func (d *wordCiteDialog) viewTop(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).Padding(10, 14).Shrink(0).Children(func() {
		ui.Icon(c, icons.Get("quote")).FontSize(15).TextColor(t.TextMuted).Shrink(0)
		for i := range d.items {
			d.viewBubble(c, t, i)
		}
		ph := tr("搜索文库...")
		if len(d.items) > 0 {
			ph = tr("再搜一篇...")
		}
		in := ui.TextInputBase(c.Key("word-cite-input"), &d.input).FontSize(14).Grow(1).MinWidth(120).
			TextColor(t.Text).Label(tr("插入引文")).Placeholder(ph)
		if d.focus {
			d.focus = false
			in.Focus()
		}
		in.OnTextKey(d.textKey)
		if in.Changed() {
			d.reload(true)
		}
	})
	ui.Box(c).FillWidth().Height(1).Background(settingsRuleColor(t))
}

func (d *wordCiteDialog) viewBubble(c *ui.Context, t *ui.Theme, i int) {
	m := margin(t)
	bg, fg := m.FillStrong, t.Text
	if i == d.active {
		bg, fg = m.AccentSoft, t.Accent
	}
	text := WordDlgBubbleText(d.items[i])
	b := ui.ButtonBase(c.Key(fmt.Sprintf("word-cite-bubble-%d", i))).Height(26).Shrink(0).
		Padding(0, 10).Radius(13).Background(bg).Cursor(ui.CursorPointer).Label(text)
	b.Children(func() {
		ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
	})
	if b.Clicked() {
		d.openEdit(i)
	}
	if !d.editing || d.active != i {
		return
	}
	pop := marginPopover(c, b, &d.editing, func() { d.viewEdit(c, t, i) })
	if pop.Dismissed() {
		d.focus = true
	}
}

func (d *wordCiteDialog) viewEdit(c *ui.Context, t *ui.Theme, i int) {
	it := &d.items[i]
	titles := WordDlgLocatorTitles()
	shownTitles := make([]string, len(titles))
	shown := tr(d.editLabel)
	for idx, raw := range titles {
		shownTitles[idx] = tr(raw)
	}
	ui.Column(c).Width(272).Padding(12).Gap(8).Children(func() {
		d.viewEditRow(c, t, tr("页码类型"), func() {
			if marginSelect(c.Key("word-cite-edit-label"), &shown, shownTitles).FontSize(12).Grow(1).Label(tr("页码类型")).Changed() {
				for idx, label := range shownTitles {
					if label == shown {
						d.editLabel = titles[idx]
						break
					}
				}
				it.Label = WordDlgLocatorFromTitle(d.editLabel)
			}
		})
		d.viewEditRow(c, t, tr("页码"), func() {
			if ui.TextInputBase(c.Key("word-cite-edit-locator"), &d.editLocator).FontSize(12).Grow(1).Label(tr("页码")).Changed() {
				it.Locator = d.editLocator
				if strings.TrimSpace(it.Locator) != "" && it.Label == "" {
					it.Label = wordDlgLocatorTypes[0].id
				}
			}
		})
		d.viewEditRow(c, t, tr("前缀"), func() {
			if ui.TextInputBase(c.Key("word-cite-edit-prefix"), &d.editPrefix).FontSize(12).Grow(1).Label(tr("前缀")).Changed() {
				it.Prefix = d.editPrefix
			}
		})
		d.viewEditRow(c, t, tr("后缀"), func() {
			if ui.TextInputBase(c.Key("word-cite-edit-suffix"), &d.editSuffix).FontSize(12).Grow(1).Label(tr("后缀")).Changed() {
				it.Suffix = d.editSuffix
			}
		})
		if ui.Checkbox(c.Key("word-cite-edit-suppress"), &d.editSuppress, tr("省略作者")).FontSize(12).Changed() {
			it.SuppressAuthor = d.editSuppress
		}
	})
}

func (d *wordCiteDialog) viewEditRow(c *ui.Context, t *ui.Theme, label string, field func()) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Width(60)
		field()
	})
}

func (d *wordCiteDialog) viewRows(c *ui.Context, t *ui.Theme) {
	if d.sel >= len(d.rows) {
		d.sel = len(d.rows) - 1
	}
	if len(d.rows) == 0 {
		d.viewEmpty(c, t)
		return
	}
	ui.Column(c).Grow(1).Clip().Children(func() {
		ui.Row(c).Padding(8, 14, 4, 14).Children(func() {
			ui.Text(c, trf("文库 · %d 条", len(d.rows))).FontSize(11).TextColor(t.TextMuted)
		})
		d.list.Selected = &d.sel
		d.list.Key = func(i int) any { return d.rows[i].id }
		d.list.SelectionColor = wordDlgRowSelBg(t)
		d.list.SelectionTextColor = t.Text
		d.list.KeepAccent = true
		list := ui.List(c, &d.list, len(d.rows), func(i int) {
			r := d.rows[i]
			ui.Row(c).Padding(8, 14).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Get("file-text")).FontSize(15).TextColor(t.TextMuted).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, r.title).FontSize(13).FontWeight(500).TextColor(t.Text).SingleLine()
					if sub := WordDlgCiteSubtitle(r); sub != "" {
						ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine()
					}
				})
				if i == d.sel {
					wordDlgKeycap(c, t, "↵")
				}
			})
		}).Grow(1)
		if list.Submitted() {
			d.addSel()
		}
	})
}

func (d *wordCiteDialog) viewEmpty(c *ui.Context, t *ui.Theme) {
	m := margin(t)
	q := strings.TrimSpace(d.input)
	ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Padding(24).Gap(6).Children(func() {
		if q != "" {
			ui.Icon(c, wordCiteEmptySVG).FontSize(24).TextColor(m.InkQuaternary)
			ui.Text(c, trf("文库里没有「%s」", q)).Font(settingsTitleFont).FontSize(15).FontWeight(600).TextColor(t.Text)
			ui.Text(c, tr("换个词试试。")).FontSize(12).TextColor(t.TextMuted)
			return
		}
		ui.Icon(c, icons.Get("search")).FontSize(22).TextColor(m.InkQuaternary)
		ui.Text(c, tr("输入作者、标题或年份搜索文库")).Font(settingsTitleFont).FontSize(15).FontWeight(600).TextColor(t.Text)
		sub := tr("支持按标题、作者和年份检索")
		if len(d.items) > 0 {
			sub = tr("也可以直接回车插入已选引文")
		}
		ui.Text(c, sub).FontSize(12).TextColor(t.TextMuted)
	})
}

func (d *wordCiteDialog) viewFoot(c *ui.Context, t *ui.Theme) {
	ui.Box(c).FillWidth().Height(1).Background(settingsRuleColor(t))
	ui.Row(c).Height(36).Shrink(0).Padding(0, 14).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			wordDlgKeycap(c, t, "↵")
			ui.Text(c, tr("选中")).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			wordDlgKeycap(c, t, "↵")
			wordDlgKeycap(c, t, "↵")
			ui.Text(c, tr("插入到 Word")).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		ui.Text(c, tr("点引文加页码")).FontSize(11).TextColor(t.TextMuted).SingleLine()
		ui.Spacer(c)
		cancel := ui.ButtonBase(c.Key("word-cite-cancel")).Cursor(ui.CursorPointer).
			AlignItems(ui.Center).Gap(6).Label(tr("取消"))
		cancel.Children(func() {
			wordDlgKeycap(c, t, "esc")
			ui.Text(c, tr("取消")).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		if cancel.Clicked() {
			d.cancel()
		}
	})
}
