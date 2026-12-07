//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/icons"
)

const (
	notesPageSize   = 20
	notesQueryDelay = 250 * time.Millisecond
)

func (r *nativeReader) applyNoteQuery(c *ui.Context) {
	n := &r.notes
	if !n.dirty || c.Now().Before(n.due) {
		return
	}
	n.dirty = false
	n.applied = strings.TrimSpace(n.query)
	n.shown = notesPageSize
	r.loadNotes()
}

func (r *nativeReader) noteEntry(key string) (string, string, bool) {
	if key == "" {
		return "", "", false
	}
	if n, ok := r.noteByKey(key); ok {
		title := noteHeading(n.Data.Note)
		if title == "" {
			title = "未命名笔记"
		}
		return title, n.Data.Note, true
	}
	for _, row := range r.notes.all {
		if row.Key == key {
			title := row.Title
			if title == "" {
				title = "未命名笔记"
			}
			return title, "", true
		}
	}
	return "", "", false
}

func notePlain(html string) string {
	return strings.NewReplacer("&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">").Replace(noteTag.ReplaceAllString(noteBreak.ReplaceAllString(html, " "), " "))
}

func (r *nativeReader) noteMatchesQuery(n connector.Item) bool {
	q := strings.ToLower(r.notes.applied)
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(noteHeading(n.Data.Note)+" "+notePlain(n.Data.Note)), q)
}

func noteAge(modified string) string {
	s := strings.TrimSpace(modified)
	when, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.UTC)
	if err != nil {
		return shortDate(s)
	}
	d := time.Since(when)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 48*time.Hour:
		return "昨天"
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	}
	return shortDate(s)
}

func (r *nativeReader) notesList(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(8, 10).Gap(6).AlignItems(ui.Center).Children(func() {
		if ui.SearchField(c, &r.notes.query).Grow(1).Placeholder("搜索笔记").Label("搜索笔记").Changed() {
			r.notes.dirty = true
			r.notes.due = c.Now().Add(notesQueryDelay)
			c.After(notesQueryDelay)
		}
		r.newNoteButton(c, t)
	})
	ui.Divider(c)
	ui.Scroll(c).Grow(1).Padding(8, 10).Gap(6).Children(func() {
		if r.notes.err != "" {
			ui.Text(c, r.notes.err).FontSize(11).TextColor(t.TextMuted)
			return
		}
		r.itemNotesSection(c, t)
		if r.opts.NoteDB != nil {
			r.allNotesSection(c, t)
		}
	})
}

func (r *nativeReader) newNoteButton(c *ui.Context, t *ui.Theme) {
	if r.opts.ReadOnly || r.opts.Notes == nil {
		return
	}
	b := ui.Button(c.Key("reader-new-note"), "").Label("新建笔记").Tooltip("新建笔记").Padding(2, 4).Radius(4)
	b.Children(func() {
		ui.Icon(c, icons.Get("plus")).FontSize(12).TextColor(t.TextMuted)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("添加条目笔记").Disabled(r.notes.parent == "").Chosen() {
			r.newNote()
		}
		if m.Item("添加独立笔记").Chosen() {
			r.newStandaloneNote()
		}
		if m.Item("从批注添加笔记").Disabled(!r.hasAnnotations()).Chosen() {
			r.addNoteFromAnnotations()
		}
	})
}

func (r *nativeReader) newStandaloneNote() {
	if r.opts.NoteDB == nil || r.opts.ReadOnly {
		r.status = "文档只读"
		return
	}
	id, err := r.opts.NoteDB.NewNote(0, 0)
	if err != nil {
		r.status = "新建笔记失败：" + err.Error()
		return
	}
	n, err := r.opts.NoteDB.Note(id)
	if err != nil {
		r.status = "新建笔记失败：" + err.Error()
		return
	}
	r.notes.open = true
	r.setContextTab(paneNotes)
	r.notes.current = n.Key
	r.loadNotes()
	r.status = "已新建独立笔记"
}

func (r *nativeReader) noteSectionHeader(c *ui.Context, t *ui.Theme, key, label string, count int) bool {
	if r.notes.folded == nil {
		r.notes.folded = map[string]bool{}
	}
	folded := r.notes.folded[key]
	b := ui.ButtonBase(c.Key("notes-"+key)).Padding(0, 8, 0, 0).Radius(4).Gap(4).Justify(ui.Start).Label(label)
	b.Children(func() {
		icon := "chevron-down"
		if folded {
			icon = "chevron-right"
		}
		ui.Icon(c, icons.Get(icon)).FontSize(10).TextColor(t.TextMuted)
		ui.Text(c, label).FontSize(12).Bold()
		ui.Text(c, fmt.Sprint(count)).FontSize(11).TextColor(t.TextMuted)
	})
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	if b.Clicked() {
		r.notes.folded[key] = !folded
	}
	return folded
}

func (r *nativeReader) noteRow(c *ui.Context, t *ui.Theme, key, title, modified, parent string) {
	if title == "" {
		title = "未命名笔记"
	}
	row := ui.Column(c).Padding(6, 8).Gap(2).Radius(6).Border(1, t.Border).Background(t.Background).Focusable().Label("笔记 " + title)
	hovered := row.Hovered()
	if hovered {
		row.Background(t.SurfaceHover)
	}
	hoverFade(row, hovered)
	row.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("notebook-pen")).FontSize(12).TextColor(t.TextMuted)
			ui.Text(c, title).FontSize(12).Bold().SingleLine().Grow(1).Shrink(1)
		})
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			if age := noteAge(modified); age != "" {
				ui.Text(c, age).FontSize(10).TextColor(t.TextMuted)
			}
			if parent != "" {
				ui.Text(c, parent).FontSize(10).TextColor(t.TextMuted).SingleLine().Shrink(1)
			}
		})
	})
	if row.Clicked() {
		r.notes.current = key
	}
}

func (r *nativeReader) itemNotesSection(c *ui.Context, t *ui.Theme) {
	var notes []connector.Item
	for _, n := range r.notes.notes {
		if r.noteMatchesQuery(n) {
			notes = append(notes, n)
		}
	}
	if r.noteSectionHeader(c, t, "items", "条目笔记", len(notes)) {
		return
	}
	switch {
	case r.notes.parent == "":
		ui.Text(c, "没有上级条目").FontSize(11).TextColor(t.TextMuted)
	case len(notes) == 0:
		ui.Text(c, "拖一条批注到这里，或点 + 新建笔记").FontSize(11).TextColor(t.TextMuted)
	default:
		for _, n := range notes {
			r.noteRow(c, t, n.Key, noteHeading(n.Data.Note), n.Data.DateModified, "")
		}
	}
}

func (r *nativeReader) allNotesSection(c *ui.Context, t *ui.Theme) {
	all := r.notes.all
	if r.noteSectionHeader(c, t, "all", "所有笔记", len(all)) {
		return
	}
	shown := r.notes.shown
	if shown <= 0 {
		shown = notesPageSize
	}
	shown = min(shown, len(all))
	for _, row := range all[:shown] {
		r.noteRow(c, t, row.Key, row.Title, row.Modified, row.ParentTitle)
	}
	if shown < len(all) {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if ui.Button(c.Key("notes-more"), "显示更多").Clicked() {
				r.notes.shown = shown + notesPageSize
			}
			ui.Text(c, fmt.Sprintf("还有 %d 条", len(all)-shown)).FontSize(10).TextColor(t.TextMuted)
		})
	}
}

func (r *nativeReader) openNoteView(c *ui.Context, key, title, html string) {
	t := c.Theme()
	back := false
	ui.Row(c).Padding(6, 8).Gap(6).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, "返回").Label("返回笔记列表").Tooltip("返回笔记列表").Clicked() {
			r.flushReaderNote()
			r.ned = nil
			r.notes.current = ""
			r.loadNotes()
			back = true
		}
		if title == "" {
			title = "未命名笔记"
		}
		ui.Text(c, title).FontSize(12).SingleLine().Grow(1).Shrink(1).TextColor(t.TextMuted)
	})
	if back {
		return
	}
	ui.Divider(c)
	ui.Column(c).Grow(1).MinWidth(0).Children(func() {
		r.noteEditor(c, key, html)
	})
}
