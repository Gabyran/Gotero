//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

const (
	paneInfo     = "info"
	paneNotes    = "notes"
	ctxPanePref  = "reader.contextPane"
	ctxPaneWidth = 320
)

func (r *nativeReader) aiEnabled() bool {
	if r.opts.App != nil {
		return r.opts.App.aiOn()
	}
	return prefFuncFeatureOn(r.opts.Pref, prefAIOn, true)
}

func (r *nativeReader) contextTab() string {
	if r.ctxTab == "" {
		r.ctxTab = paneInfo
		if r.opts.NoteDB != nil {
			switch v := r.opts.NoteDB.Pref(ctxPanePref, ""); v {
			case paneNotes, paneAIChat:
				r.ctxTab = v
			}
		}
	}
	if r.ctxTab == paneAIChat && !r.aiEnabled() {
		return paneInfo
	}
	return r.ctxTab
}

func (r *nativeReader) setContextTab(tab string) {
	r.ctxTab = tab
	if tab == paneInfo {
		r.info = nil
	}
	if r.opts.NoteDB != nil {
		r.opts.NoteDB.SetPref(ctxPanePref, tab)
	}
}

func (r *nativeReader) toggleContext() {
	r.notes.open = !r.notes.open
	if r.notes.open {
		r.info = nil
		if r.contextTab() == paneNotes {
			r.loadNotes()
		}
	}
}

func (r *nativeReader) toggleAIChat() {
	switch {
	case !r.notes.open:
		r.notes.open = true
		r.setContextTab(paneAIChat)
	case r.contextTab() == paneAIChat:
		r.notes.open = false
	default:
		r.setContextTab(paneAIChat)
	}
}

func (r *nativeReader) contextPane(c *ui.Context) {
	t := c.Theme()
	w := float32(ctxPaneWidth)
	if r.contextTab() == paneAIChat {
		w = aiPaneWidth
	}
	pane := ui.Column(c).Width(w).Basis(w).Fill().Background(t.Surface).Label("右侧窗格")
	if _, over := ui.DragOver[annotDrag](pane); over {
		pane.Border(2, t.Accent)
	}
	if d, ok := ui.Drop[annotDrag](pane); ok {
		r.addToNote(d.key)
	}
	pane.Children(func() {
		r.contextSwitch(c, t)
		ui.Divider(c)
		switch r.contextTab() {
		case paneNotes:
			r.notesView(c)
		case paneAIChat:
			r.aiView(c)
		default:
			r.infoView(c)
		}
	})
}

func (r *nativeReader) contextSwitch(c *ui.Context, t *ui.Theme) {
	tab := r.contextTab()
	ui.Row(c).Padding(6, 8).Gap(4).AlignItems(ui.Center).Children(func() {
		for _, it := range []struct{ id, icon, label string }{
			{paneInfo, "file-text", "条目信息"},
			{paneNotes, "notebook-pen", "笔记"},
			{paneAIChat, "message-square-text", "问答"},
		} {
			it.label = tr(it.label)
			b := ui.ButtonBase(c.Key("context-"+it.id)).Padding(3, 7).Radius(5).Gap(4).AlignItems(ui.Center).Label(it.label).Tooltip(it.label)
			switch {
			case tab == it.id:
				b.Background(t.Background).Border(1, t.Border)
			case b.Hovered():
				b.Background(t.SurfaceHover)
			}
			b.Children(func() {
				ui.Icon(c, icons.Get(it.icon)).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, it.label).FontSize(11)
			})
			if b.Clicked() {
				r.setContextTab(it.id)
			}
		}
		ui.Spacer(c)
	})
}

func (r *nativeReader) detailItem() (int64, error) {
	st := r.opts.NoteDB
	if st == nil || r.opts.Key == "" {
		return 0, fmt.Errorf("没有条目信息")
	}
	id, err := st.ItemIDByKey(r.opts.LibraryID, r.opts.Key)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, fmt.Errorf("找不到这个附件")
	}
	if r.opts.Notes == nil {
		return id, nil
	}
	att, err := r.opts.Notes.Item(context.Background(), r.opts.LibraryID, r.opts.Key)
	if err != nil || att.Data.ParentItem == "" {
		return id, nil
	}
	parent, err := st.ItemIDByKey(r.opts.LibraryID, att.Data.ParentItem)
	if err != nil || parent == 0 {
		return id, nil
	}
	return parent, nil
}

func (r *nativeReader) itemDetail() (*store.Detail, error) {
	if r.info != nil {
		return r.info, nil
	}
	id, err := r.detailItem()
	if err != nil {
		return nil, err
	}
	d, err := r.opts.NoteDB.Detail(id)
	if err != nil {
		return nil, err
	}
	r.info, r.infoFor = d, id
	return d, nil
}

func (r *nativeReader) infoView(c *ui.Context) {
	t := c.Theme()
	d, err := r.itemDetail()
	if err != nil || d == nil {
		msg := "没有条目信息"
		if err != nil {
			msg = err.Error()
		}
		ui.Text(c, msg).FontSize(11).TextColor(t.TextMuted).Padding(8, 12)
		return
	}
	a, edit := r.opts.App, false
	var open func(string)
	if a != nil {
		open = a.openInBrowser
		edit = a.canEditItem(d)
		if edit {
			a.ed.target = d
			a.syncEdit()
		}
	}
	ui.Column(c).Shrink(0).Padding(10, 14, 8, 14).Gap(3).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
			ui.Icon(c, icons.ItemType(d.Type)).FontSize(15).TextColor(t.TextMuted).Margin(2, 0, 0, 0)
			if edit {
				a.editableValue(c, t, "head", fieldText(d, titleField(d.Type)), valueOpts{label: "条目标题", placeholder: "(无标题)", size: 14.5, bold: true, area: true})
				return
			}
			title := d.Title
			if title == "" {
				title = "(无标题)"
			}
			ui.Text(c, title).FontSize(14.5).Bold().MaxLines(3).Grow(1).Shrink(1)
		})
		var sub []string
		if w := creatorSummary(d.Creators); w != "" {
			sub = append(sub, w)
		}
		if y := displayDate(d.Date); len(y) >= 4 {
			sub = append(sub, y[:4])
		}
		sub = append(sub, typeName(d.Type))
		ui.Text(c, strings.Join(sub, " · ")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		if r.opts.OnShowItem != nil {
			ui.Row(c).Children(func() {
				b := ui.ButtonBase(c.Key("info-locate")).Padding(2, 6).Radius(5).Gap(4).AlignItems(ui.Center).Label("在文库中显示").Tooltip("在文库中显示")
				hovered := b.Hovered()
				if hovered {
					b.Background(t.SurfaceHover)
				}
				hoverFade(b, hovered)
				b.Children(func() {
					ui.Icon(c, icons.Get("search")).FontSize(11).TextColor(t.TextMuted)
					ui.Text(c, "在文库中显示").FontSize(11).TextColor(t.TextMuted)
				})
				if b.Clicked() {
					r.opts.OnShowItem(d.ID)
				}
			})
		}
	})
	ui.Divider(c)
	ui.Scroll(c).Grow(1).Padding(2, 14, 16, 14).Children(func() {
		ui.Column(c).Gap(4).Children(func() {
			if edit {
				a.section(c, secInfo, "信息", 0, func() { a.infoEdit(c, t) })
				a.abstractSection(c, t)
				a.tagSection(c, t)
				return
			}
			infoSection(c, t, "信息", 0, func() { infoGrid(c, t, d, open, nil) })
			if abs := fieldValue(d.Fields, "abstractNote"); abs != "" {
				infoSection(c, t, "摘要", 0, func() {
					ui.Text(c, abs).FontSize(12.5).LineHeight(1.45).Selectable()
				})
			}
			if len(d.Tags) > 0 {
				infoSection(c, t, "标签", len(d.Tags), func() {
					a.tagChips(c, t, d.Tags)
				})
			}
		})
	})
	if edit {
		a.typeDialog(c)
		a.tagClearDialog(c)
	}
}

func infoSection(c *ui.Context, t *ui.Theme, title string, count int, body func()) {
	ui.Row(c).Padding(9, 0, 6, 0).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).Bold().FontSize(12.5)
		if count > 0 {
			ui.Text(c, fmt.Sprint(count)).FontSize(11.5).TextColor(t.TextMuted)
		}
	})
	ui.Column(c).Gap(4).Padding(0, 0, 8, 0).Children(body)
	ui.Divider(c)
}
