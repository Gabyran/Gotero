package app

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/icons"
)

const (
	notesPageSize   = 20
	notesQueryDelay = 250 * time.Millisecond
)

func (r *nativeReader) applyNoteQueryNow() {
	n := r.notesPtr()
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
			title = tr("未命名笔记")
		}
		return title, n.Data.Note, true
	}
	for _, row := range r.notesPtr().all {
		if row.Key == key {
			title := row.Title
			if title == "" {
				title = tr("未命名笔记")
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
	q := strings.ToLower(r.notesPtr().applied)
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(noteHeading(n.Data.Note)+" "+notePlain(n.Data.Note)), q)
}

func noteAge(modified string) string {
	str := strings.TrimSpace(modified)
	when, err := time.ParseInLocation("2006-01-02 15:04:05", str, time.UTC)
	if err != nil {
		return shortDate(str)
	}
	d := time.Since(when)
	switch {
	case d < time.Minute:
		return tr("刚刚")
	case d < time.Hour:
		return trf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return trf("%d 小时前", int(d.Hours()))
	case d < 48*time.Hour:
		return tr("昨天")
	case d < 7*24*time.Hour:
		return trf("%d 天前", int(d.Hours()/24))
	}
	return shortDate(str)
}

func (r *nativeReader) notesList() {
	c := ui.Current()
	np := r.notesPtr()
	sg := r.wp3bSigs()
	querySig := ui.NewSignal(np.query)
	var cancelQuery func()
	ui.OnCleanup(func() {
		if cancelQuery != nil {
			cancelQuery()
		}
	})
	ui.Watch(querySig.Get, func(q string, _ string) {
		if np.query == q {
			return
		}
		np.query = q
		np.dirty = true
		np.due = c.Now().Add(notesQueryDelay)
		if cancelQuery != nil {
			cancelQuery()
		}
		cancelQuery = c.After(notesQueryDelay, func() {
			r.applyNoteQueryNow()
		})
	})

	ui.Row().Style(s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ns := ui.SearchField(querySig).
			Placeholder(tr("搜索笔记")).
			Label(tr("搜索笔记")).
			Style(s.Grow(1))
		if r.opts.App != nil {
			r.opts.App.trackReaderTextInput(ns)
		}
		r.newNoteButton()
	})
	ui.Divider()
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Dynamic(func() {
			sg.notesRev.Get()
			ui.Column().Style(s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup)).Children(func() {
				if np.err != "" {
					ui.Text(np.err).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					return
				}
				r.itemNotesSection()
				if r.opts.NoteDB != nil {
					r.allNotesSection()
				}
			})
		})
	})
}

func (r *nativeReader) newNoteButton() {
	if r.opts.ReadOnly || r.opts.Notes == nil {
		return
	}
	b := ui.Button("").Key("reader-new-note").Label(tr("新建笔记")).Tooltip(tr("新建笔记")).Style(
		s.Padding(spaceHair, spaceTight), s.Radius(4),
	)
	b.Children(func() {
		ui.Icon(icons.Get("plus")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		np := r.notesPtr()
		m.Item(tr("添加条目笔记")).Disabled(np.parent == "").OnClick(func() {
			r.newNote()
		})
		m.Item(tr("添加独立笔记")).OnClick(func() {
			r.newStandaloneNote()
		})
		m.Item(tr("从批注添加笔记")).Disabled(!r.wp3bHasAnnotations()).OnClick(func() {
			r.addNoteFromAnnotations()
			r.wp3bBumpNotes()
		})
	})
}

func (r *nativeReader) wp3bHasAnnotations() bool {
	if len(hubScopeOptions) > 0 {
		return r.hasAnnotations()
	}
	return len(r.annots) > 0
}

func (r *nativeReader) newStandaloneNote() {
	if r.opts.NoteDB == nil || r.opts.ReadOnly {
		r.status = tr("文档只读")
		r.wp3bBump()
		return
	}
	id, err := r.opts.NoteDB.NewNote(0, 0)
	if err != nil {
		r.status = trf("新建笔记失败：%s", err.Error())
		r.wp3bBump()
		return
	}
	n, err := r.opts.NoteDB.Note(id)
	if err != nil {
		r.status = trf("新建笔记失败：%s", err.Error())
		r.wp3bBump()
		return
	}
	np := r.notesPtr()
	np.open = true
	r.setContextTab(paneNotes)
	np.current = n.Key
	r.loadNotes()
	r.status = tr("已新建独立笔记")
	r.wp3bBumpNotes()
	r.wp3bBump()
}

func (r *nativeReader) noteSectionHeader(key, label string, count int) bool {
	np := r.notesPtr()
	if np.folded == nil {
		np.folded = map[string]bool{}
	}
	folded := np.folded[key]
	b := ui.ButtonBase().Key("notes-" + key).Label(label).OnClick(func() {
		np.folded[key] = !folded
		r.wp3bBumpNotes()
	}).Style(
		s.Padding(0, spaceGroup, 0, 0), s.Radius(4), s.Gap(spaceTight), s.Justify(s.Start),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	)
	b.Children(func() {
		icon := "chevron-down"
		if folded {
			icon = "chevron-right"
		}
		ui.Icon(icons.Get(icon)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Bold))
		ui.Text(fmt.Sprint(count)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
	return folded
}

func (r *nativeReader) noteRow(key, title, modified, parent string) {
	if title == "" {
		title = tr("未命名笔记")
	}
	row := ui.Column().Focusable().Label(trf("笔记 %s", title)).OnClick(func() {
		r.notesPtr().current = key
		r.wp3bBumpNotes()
	}).Style(
		s.Padding(spaceGroup, spaceGroup), s.Gap(spaceTight), s.Radius(6),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Background),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	)
	row.Children(func() {
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.Get("notebook-pen")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.Grow(1), s.Shrink(1))
		})
		ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
			if age := noteAge(modified); age != "" {
				ui.Text(age).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			}
			if parent != "" {
				ui.Text(parent).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
			}
		})
	})
}

func (r *nativeReader) itemNotesSection() {
	np := r.notesPtr()
	var notes []connector.Item
	for _, n := range np.notes {
		if r.noteMatchesQuery(n) {
			notes = append(notes, n)
		}
	}
	if r.noteSectionHeader("items", tr("条目笔记"), len(notes)) {
		return
	}
	switch {
	case np.parent == "":
		ui.Text(tr("没有上级条目")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	case len(notes) == 0:
		ui.Text(tr("拖一条批注到这里，或点 + 新建笔记")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	default:
		for _, n := range notes {
			r.noteRow(n.Key, noteHeading(n.Data.Note), n.Data.DateModified, "")
		}
	}
}

func (r *nativeReader) allNotesSection() {
	np := r.notesPtr()
	all := np.all
	if r.noteSectionHeader("all", tr("所有笔记"), len(all)) {
		return
	}
	shown := np.shown
	if shown <= 0 {
		shown = notesPageSize
	}
	shown = min(shown, len(all))
	for _, row := range all[:shown] {
		r.noteRow(row.Key, row.Title, row.Modified, row.ParentTitle)
	}
	if shown < len(all) {
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Button(tr("显示更多")).Key("notes-more").OnClick(func() {
				np.shown = shown + notesPageSize
				r.wp3bBumpNotes()
			})
			ui.Text(trf("还有 %d 条", len(all)-shown)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
	}
}

func (r *nativeReader) openNoteView(key, title, html string) {
	np := r.notesPtr()
	ui.Row().Style(s.Padding(spaceGroup, spaceGroup), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Button(tr("返回")).Label(tr("返回笔记列表")).Tooltip(tr("返回笔记列表")).OnClick(func() {
			r.flushReaderNote()
			*r.nedPtr() = nil
			np.current = ""
			r.loadNotes()
			r.wp3bBumpNotes()
		})
		shownTitle := title
		if shownTitle == "" {
			shownTitle = tr("未命名笔记")
		}
		ui.Text(shownTitle).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.TextColor(s.Palette.TextMuted))
	})
	ui.Divider()
	ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
		r.noteEditor(key, html)
	})
}
