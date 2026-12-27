package app

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/wordint"
	"gotero/model"
)

const wordNoteSnippetMax = 120

type wordNoteRow struct {
	id          int64
	kind        string
	title       string
	snippet     string
	parentID    int64
	parentTitle string
	pageLabel   string
	modified    string
	html        string
}

type wordNoteResult struct {
	noteID       int64
	html         string
	switchToCite bool
	citeItem     wordint.CitationDialogItem
	ok           bool
}

type wordNoteDialog struct {
	a   *App
	win *mygo.Window

	input *ui.Signal[string]
	rows  *ui.Signal[[]wordNoteRow]
	sel   *ui.Signal[int64]
	list  *ui.ListElement[wordNoteRow, int64]
	seq   atomic.Int64

	done chan wordNoteResult
	once sync.Once
}

func wordNoteText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

func wordNoteCountLabel(n int) string {
	if i18n.Current() == i18n.EnUS {
		return fmt.Sprintf("Notes · %d", n)
	}
	return fmt.Sprintf("笔记 · %d 条", n)
}

func wordNoteEmptyQueryLabel(q string) string {
	if i18n.Current() == i18n.EnUS {
		return fmt.Sprintf("No notes matching %q", q)
	}
	return fmt.Sprintf("没有找到「%s」相关笔记", q)
}

func newWordNoteDialog(a *App) *wordNoteDialog {
	return &wordNoteDialog{
		a:     a,
		input: ui.NewSignal(""),
		rows:  ui.NewSignalFunc([]wordNoteRow(nil), slices.Equal[[]wordNoteRow]),
		sel:   ui.NewSignal[int64](0),
		done:  make(chan wordNoteResult, 1),
	}
}

func (d *wordNoteDialog) setRows(rows []wordNoteRow) {
	var first int64
	if len(rows) > 0 {
		first = rows[0].id
	}
	d.sel.Set(first)
	d.rows.Set(rows)
}

func (a *App) wordNoteRowFromStore(r store.NoteRow) wordNoteRow {
	title := strings.TrimSpace(r.Title)
	snippet := ""
	if n, err := a.st.Note(r.ID); err == nil && n != nil {
		if title == "" {
			title = strings.TrimSpace(store.NoteTitle(n.HTML))
		}
		plain := strings.TrimSpace(model.StripHTML(n.HTML))
		if title != "" && strings.HasPrefix(plain, title) {
			rest := strings.TrimSpace(strings.TrimPrefix(plain, title))
			if rest != "" {
				plain = rest
			}
		}
		snippet = clipNoteRunes(plain, wordNoteSnippetMax)
	}
	if title == "" {
		title = wordNoteText("无标题笔记", "Untitled Note")
	}
	return wordNoteRow{
		id:          r.ID,
		kind:        "note",
		title:       title,
		snippet:     snippet,
		parentID:    r.Parent,
		parentTitle: strings.TrimSpace(r.ParentTitle),
		modified:    r.Modified,
	}
}

func wordAnnotationPageLabel(page, position string) string {
	if p := strings.TrimSpace(page); p != "" {
		return p
	}
	if strings.TrimSpace(position) == "" {
		return ""
	}
	var pos struct {
		PageIndex *int `json:"pageIndex"`
	}
	if json.Unmarshal([]byte(position), &pos) == nil && pos.PageIndex != nil && *pos.PageIndex >= 0 {
		return strconv.Itoa(*pos.PageIndex + 1)
	}
	return ""
}

func (a *App) wordAnnotationHTML(parentID int64, text, comment, pageLabel string) string {
	var b strings.Builder
	b.WriteString(`<div data-schema-version="9">`)
	if text != "" || parentID > 0 {
		b.WriteString(`<p>`)
		if text != "" {
			b.WriteString(`“`)
			b.WriteString(html.EscapeString(text))
			b.WriteString(`”`)
		}
		if parentID > 0 {
			if key, err := a.st.ItemKey(parentID); err == nil && key != "" {
				uri := "http://zotero.org/users/local/" + a.wordLocalUserKey() + "/items/" + key
				item := map[string]any{"uris": []string{uri}}
				if pageLabel != "" {
					item["locator"] = pageLabel
					item["label"] = wordDlgLocatorTypes[0].id
				}
				payload := map[string]any{
					"citationItems": []any{item},
					"properties":    map[string]any{},
				}
				if raw, err := json.Marshal(payload); err == nil {
					if text != "" {
						b.WriteByte(' ')
					}
					preview := key
					if pageLabel != "" {
						preview = "p. " + pageLabel
					}
					b.WriteString(`<span class="citation" data-citation="`)
					b.WriteString(html.EscapeString(url.PathEscape(string(raw))))
					b.WriteString(`">(<span class="citation-item">`)
					b.WriteString(html.EscapeString(preview))
					b.WriteString(`</span>)</span>`)
				}
			}
		}
		b.WriteString(`</p>`)
	}
	if comment != "" {
		b.WriteString(`<p>`)
		b.WriteString(html.EscapeString(comment))
		b.WriteString(`</p>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func (a *App) wordAnnotationRows(libID int, qLower string) []wordNoteRow {
	if a.st == nil {
		return nil
	}
	r, err := a.st.Query(`SELECT i.id AS id, i.modified AS modified, a.text AS text, a.comment AS comment,
			a.page AS page, a.position AS position,
			COALESCE(p.id, 0) AS parent_id, COALESCE(p.title, att.title, '') AS parent_title
		FROM annotations a
		JOIN items i ON i.id = a.item
		JOIN items att ON att.id = a.parent
		LEFT JOIN items p ON p.id = att.parent
		WHERE i.deleted = 0 AND att.deleted = 0 AND i.library = ?
		ORDER BY i.modified DESC, i.id DESC
		LIMIT ?`, libID, wordDlgScanLimit)
	if err != nil {
		return nil
	}
	var out []wordNoteRow
	for r.Next() {
		id := r.Int("id")
		modified := r.Str("modified")
		text := strings.TrimSpace(r.Str("text"))
		comment := strings.TrimSpace(r.Str("comment"))
		parentID := r.Int("parent_id")
		parentTitle := strings.TrimSpace(r.Str("parent_title"))
		pageLabel := wordAnnotationPageLabel(r.Str("page"), r.Str("position"))
		if qLower != "" {
			if !strings.Contains(strings.ToLower(text), qLower) &&
				!strings.Contains(strings.ToLower(comment), qLower) &&
				!strings.Contains(strings.ToLower(parentTitle), qLower) &&
				!strings.Contains(strings.ToLower(pageLabel), qLower) {
				continue
			}
		}
		title := clipNoteRunes(text, 60)
		if title == "" {
			title = clipNoteRunes(comment, 60)
		}
		if title == "" {
			title = wordNoteText("批注", "Annotation")
		}
		snippet := ""
		if text != "" && comment != "" {
			snippet = clipNoteRunes(comment, wordNoteSnippetMax)
		} else if text != "" {
			snippet = clipNoteRunes(text, wordNoteSnippetMax)
		}
		out = append(out, wordNoteRow{
			id:          id,
			kind:        "annotation",
			title:       title,
			snippet:     snippet,
			parentID:    parentID,
			parentTitle: parentTitle,
			pageLabel:   pageLabel,
			modified:    modified,
			html:        a.wordAnnotationHTML(parentID, text, comment, pageLabel),
		})
	}
	return out
}

func (a *App) wordCiteItemForNoteRow(r wordNoteRow) wordint.CitationDialogItem {
	if r.parentID <= 0 {
		return wordint.CitationDialogItem{}
	}
	item := wordint.CitationDialogItem{
		ItemID: r.parentID,
		Title:  r.parentTitle,
	}
	if rows := a.wordCiteRows([]int64{r.parentID}, 1); len(rows) > 0 {
		item.Title = rows[0].title
		item.Creators = rows[0].creators
		item.Year = rows[0].year
		item.Container = rows[0].container
	}
	if r.pageLabel != "" {
		item.Locator = r.pageLabel
		item.Label = wordDlgLocatorTypes[0].id
	}
	return item
}

func clipNoteRunes(s string, maxLen int) string {
	rs := []rune(s)
	if len(rs) <= maxLen {
		return s
	}
	return string(rs[:maxLen]) + "…"
}

func (a *App) wordNoteSearch(q string) []wordNoteRow {
	q = strings.TrimSpace(q)
	qLower := strings.ToLower(q)
	libs, err := a.st.Libraries(context.Background())
	var libIDs []int
	if err == nil {
		for _, lib := range libs {
			libIDs = append(libIDs, lib.ID)
		}
	}
	if len(libIDs) == 0 {
		libIDs = []int{1}
	}

	seen := map[int64]bool{}
	var items []wordNoteRow

	for _, libID := range libIDs {
		rows, err := a.st.ListNotes(libID, q, wordDlgResultLimit)
		if err == nil {
			for _, r := range rows {
				if seen[r.ID] {
					continue
				}
				seen[r.ID] = true
				items = append(items, a.wordNoteRowFromStore(r))
			}
		}
		for _, ar := range a.wordAnnotationRows(libID, qLower) {
			if seen[ar.id] {
				continue
			}
			seen[ar.id] = true
			items = append(items, ar)
		}
	}

	if qLower != "" && len(items) < wordDlgResultLimit {
		for _, libID := range libIDs {
			rows, err := a.st.ListNotes(libID, "", wordDlgScanLimit)
			if err != nil {
				continue
			}
			for _, r := range rows {
				if seen[r.ID] {
					continue
				}
				nr := a.wordNoteRowFromStore(r)
				if strings.Contains(strings.ToLower(nr.title), qLower) ||
					strings.Contains(strings.ToLower(nr.snippet), qLower) ||
					strings.Contains(strings.ToLower(nr.parentTitle), qLower) {
					seen[r.ID] = true
					items = append(items, nr)
				}
			}
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].modified != items[j].modified {
			return items[i].modified > items[j].modified
		}
		return items[i].id > items[j].id
	})
	if len(items) > wordDlgResultLimit {
		items = items[:wordDlgResultLimit]
	}
	return items
}

func (a *App) wordNoteContent(ctx context.Context, noteID int64) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	n, err := a.st.Note(noteID)
	if err == nil && n != nil {
		return n.HTML, nil
	}
	if a.st != nil {
		r, qerr := a.st.Query(`SELECT a.text AS text, a.comment AS comment, a.page AS page, a.position AS position,
				COALESCE(p.id, 0) AS parent_id
			FROM annotations a
			JOIN items att ON att.id = a.parent
			LEFT JOIN items p ON p.id = att.parent
			WHERE a.item = ?`, noteID)
		if qerr == nil && r.Next() {
			return a.wordAnnotationHTML(
				r.Int("parent_id"),
				strings.TrimSpace(r.Str("text")),
				strings.TrimSpace(r.Str("comment")),
				wordAnnotationPageLabel(r.Str("page"), r.Str("position")),
			), nil
		}
	}
	return "", err
}

func (a *App) wordSelectNote(ctx context.Context) (int64, bool, error) {
	defer a.word.dlg.Store(nil)
	res, ok, err := a.wordNoteOrCiteRun(ctx)
	return res.NoteID, ok, err
}

func (a *App) wordNoteOrCiteRun(ctx context.Context) (wordint.NoteDialogResult, bool, error) {
	if err := ctx.Err(); err != nil {
		return wordint.NoteDialogResult{}, false, err
	}
	d := newWordNoteDialog(a)
	d.setRows(a.wordNoteSearch(""))
	d.win = a.wordDlgWindow(wordNoteText("插入笔记", "Insert Note"), 640, 420, d.view)
	d.win.OnClosed(func() { d.settle(wordNoteResult{}, false) })
	a.wordDlgShow(d.win)
	select {
	case r := <-d.done:
		if !r.ok {
			return wordint.NoteDialogResult{}, false, nil
		}
		out := wordint.NoteDialogResult{
			NoteID:       r.noteID,
			HTML:         r.html,
			SwitchToCite: r.switchToCite,
		}
		if r.switchToCite && r.citeItem.ItemID > 0 {
			out.CiteItems = []wordint.CitationDialogItem{r.citeItem}
		}
		return out, true, nil
	case <-ctx.Done():
		d.win.Close()
		return wordint.NoteDialogResult{}, false, ctx.Err()
	}
}

func (d *wordNoteDialog) settle(r wordNoteResult, closeWin bool) {
	first := false
	d.once.Do(func() {
		first = true
		d.done <- r
	})
	if first && closeWin && d.win != nil {
		d.win.Close()
	}
}

func (d *wordNoteDialog) post(f func()) {
	if d.win != nil {
		d.win.Update(f)
		return
	}
	d.a.onUI(f)
}

func (d *wordNoteDialog) reload(delay bool) {
	seq := d.seq.Add(1)
	q := strings.TrimSpace(d.input.Peek())
	a := d.a
	a.bg(func() {
		if delay {
			time.Sleep(wordDlgSearchDelay)
		}
		if d.seq.Load() != seq {
			return
		}
		rows := a.wordNoteSearch(q)
		d.post(func() {
			if d.seq.Load() != seq {
				return
			}
			d.setRows(rows)
		})
	})
}

func (d *wordNoteDialog) selIndex() int {
	id := d.sel.Peek()
	for i, r := range d.rows.Peek() {
		if r.id == id {
			return i
		}
	}
	return -1
}

func (d *wordNoteDialog) move(delta int) {
	rows := d.rows.Peek()
	if len(rows) == 0 {
		return
	}
	i := min(max(d.selIndex()+delta, 0), len(rows)-1)
	d.sel.Set(rows[i].id)
	if d.list != nil {
		d.list.ScrollTo(i, 0)
	}
}

func (d *wordNoteDialog) selectedRow() (wordNoteRow, bool) {
	id := d.sel.Peek()
	rows := d.rows.Peek()
	if id == 0 && len(rows) > 0 {
		return rows[0], true
	}
	for _, r := range rows {
		if r.id == id {
			return r, true
		}
	}
	return wordNoteRow{}, false
}

func (d *wordNoteDialog) canSwitchToCite() bool {
	id := d.sel.Get()
	rows := d.rows.Get()
	if id == 0 {
		if len(rows) == 0 {
			return false
		}
		return rows[0].parentID > 0
	}
	for _, r := range rows {
		if r.id == id {
			return r.parentID > 0
		}
	}
	return false
}

func (d *wordNoteDialog) confirmSel() {
	r, ok := d.selectedRow()
	if !ok {
		return
	}
	d.settle(wordNoteResult{noteID: r.id, html: r.html, ok: true}, true)
}

func (d *wordNoteDialog) switchToCite() {
	r, ok := d.selectedRow()
	if !ok || r.parentID <= 0 {
		return
	}
	item := d.a.wordCiteItemForNoteRow(r)
	d.settle(wordNoteResult{
		noteID:       r.id,
		html:         r.html,
		switchToCite: true,
		citeItem:     item,
		ok:           true,
	}, true)
}

func (d *wordNoteDialog) cancel() {
	d.settle(wordNoteResult{}, true)
}

func (d *wordNoteDialog) textKey(k ui.TextKey) bool {
	switch k.Key {
	case ui.KeyEnter:
		if k.Mods != 0 {
			return false
		}
		d.confirmSel()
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
	}
	return false
}

func (d *wordNoteDialog) view() {
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, d.cancel)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Padding(spaceSection, spaceInset, spaceInset, spaceInset)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr {
				if c.Theme().Dark {
					return s.Of()
				}
				return s.Shadow(s.BoxShadow{Y: 4, Blur: 14, Color: s.RGBA(0, 0, 0, 0.06)})
			})).Children(func() {
			d.viewTop()
			d.viewRows()
			d.viewFoot()
		})
	})
}

func (d *wordNoteDialog) viewTop() {
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Padding(spacePair, spaceInset), s.NoShrink(true)).Children(func() {
		ui.Icon(icons.Get("file-text")).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		in := ui.TextInputBase(d.input).
			Placeholder(wordNoteText("搜索笔记标题、正文或所属文献...", "Search note titles, content, or parent items...")).
			OnTextKey(d.textKey).
			OnChange(func() { d.reload(true) })
		in.Label(wordNoteText("插入笔记", "Insert Note")).AutoFocus().
			Style(s.FontSize(14), s.Grow(1), s.MinWidth(120), s.TextColor(s.Palette.Text))
	})
	wordDlgRule()
}

func (d *wordNoteDialog) viewRows() {
	type state struct{ rows, query bool }
	ui.DynamicOn(func() state {
		if len(d.rows.Get()) > 0 {
			return state{rows: true}
		}
		return state{query: strings.TrimSpace(d.input.Get()) != ""}
	}, func(st state) {
		if !st.rows {
			d.list = nil
			d.viewEmpty(st.query)
			return
		}
		ui.Column().Style(s.Grow(1), s.Overflow(s.Clip)).Children(func() {
			ui.Row().Style(s.Padding(spaceGroup, spaceInset, spaceTight, spaceInset)).Children(func() {
				ui.Text(func() string { return wordNoteCountLabel(len(d.rows.Get())) }).
					Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
			list := ui.List(d.rows, func(r wordNoteRow) int64 { return r.id }, func(r wordNoteRow, _ ui.ListRow) {
				c := ui.Current()
				badge := r.parentTitle
				if r.kind == "annotation" {
					switch {
					case r.pageLabel != "" && badge != "":
						badge = fmt.Sprintf("p. %s · %s", r.pageLabel, badge)
					case r.pageLabel != "":
						badge = fmt.Sprintf("p. %s · %s", r.pageLabel, wordNoteText("批注", "Annotation"))
					case badge != "":
						badge = wordNoteText("批注 · ", "Annotation · ") + badge
					default:
						badge = wordNoteText("批注", "Annotation")
					}
				} else if badge == "" {
					badge = wordNoteText("独立笔记", "Standalone Note")
				}
				iconName := "file-text"
				if r.kind == "annotation" {
					iconName = "quote"
				}
				ui.Row().Style(s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Icon(icons.Get(iconName)).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
							ui.Text(r.title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Grow(1))
							wordDlgPill(badge, s.Dynamic(func() s.Attr {
								return s.Background(margin(c.Theme()).FillStrong)
							}), s.TextColor(s.Palette.TextMuted))
						})
						if r.snippet != "" {
							ui.Text(r.snippet).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						}
					})
					ui.Show(func() bool { return d.sel.Get() == r.id }, func() { wordDlgKeycap("↵") })
				})
			})
			list.Element.KeepFocus().TabStop(false)
			d.list = list.Select(d.sel).SelectionColor(wordDlgRowSel).SelectionTextColor(s.Palette.Text).
				RowStyle(s.Radius(0)).RowLabel(func(r wordNoteRow) string { return r.title }).
				OnActivate(func(r wordNoteRow) {
					d.sel.Set(r.id)
					d.confirmSel()
				})
			d.list.Style(s.Grow(1))
		})
	})
}

func (d *wordNoteDialog) viewEmpty(query bool) {
	c := ui.Current()
	faint := s.TextColor(func() s.Color { return margin(c.Theme()).InkQuaternary })
	title := s.Of(s.Font(settingsTitleFont), s.FontSize(15), s.FontWeight(600), s.TextColor(s.Palette.Text))
	hint := s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(spaceSection), s.Gap(spaceGroup)).Children(func() {
		if query {
			ui.Icon(icons.Get("search-x")).Style(s.FontSize(24), faint)
			ui.Text(func() string { return wordNoteEmptyQueryLabel(strings.TrimSpace(d.input.Get())) }).Style(title)
			ui.Text(wordNoteText("换个关键词试试。", "Try another keyword.")).Style(hint)
			return
		}
		ui.Icon(icons.Get("file-text")).Style(s.FontSize(22), faint)
		ui.Text(wordNoteText("暂无笔记", "No notes yet")).Style(title)
		ui.Text(wordNoteText("在文库或阅读器中创建笔记后即可在此插入", "Create notes in your library or reader to insert them here.")).Style(hint)
	})
}

func (d *wordNoteDialog) viewFoot() {
	wordDlgRule()
	hint := func(text string) {
		ui.Text(text).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	}
	ui.Row().Style(s.Height(40), s.NoShrink(true), s.Padding(0, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
			wordDlgKeycap("↑↓")
			hint(wordNoteText("选择", "Select"))
		})
		ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
			wordDlgKeycap("↵")
			hint(wordNoteText("插入到 Word", "Insert into Word"))
		})
		ui.Spacer()
		ui.Button(wordNoteText("取消", "Cancel")).OnClick(d.cancel).Style(s.Height(26))
		ui.Button(wordNoteText("改为插入引文", "Cite Source")).OnClick(d.switchToCite).
			Disabled(func() bool { return !d.canSwitchToCite() }).
			Style(s.Height(26))
		ui.Button(wordNoteText("插入笔记", "Insert Note")).OnClick(d.confirmSel).
			Disabled(func() bool { return d.sel.Get() == 0 }).
			Style(s.Height(26))
	})
}
