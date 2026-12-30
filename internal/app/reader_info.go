package app

import (
	"context"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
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
	r.rememberContext()
}

func (r *nativeReader) rememberContext() {
	rememberOpen(r.opts.PrefSet, prefReaderContext, r.notes.open)
}

func (r *nativeReader) restoreContext() {
	if !prefFuncFeatureOn(r.opts.Pref, prefReaderContext, false) {
		return
	}
	r.notes.open = true
	if r.contextTab() == paneNotes {
		r.loadNotesFromStore()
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
	r.rememberContext()
}

var (
	ctxDropLook   = s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
	ctxTabLook    = s.Of(s.Padding(spaceTight, spaceGroup), s.Radius(5), s.Gap(spaceTight), s.Align(s.Center), readerHoverBg)
	ctxTabOnLook  = s.Of(s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	infoMutedLook = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
)

func (r *nativeReader) contextPane() {
	sg := r.sig()
	over := ui.NewSignal(false)
	pane := ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface),
		s.Basis(func() float32 {
			if sg.ctxTab.Get() == paneAIChat {
				return aiPaneWidth
			}
			return ctxPaneWidth
		}),
		s.When(over, ctxDropLook),
	).Label("右侧窗格")
	pane.OnDrop(func(d annotDrag, _ ui.Point) {
		over.Set(false)
		r.addToNote(d.key)
		r.changed()
	})
	pane.OnDragOver(func(_ annotDrag, in bool) { over.Set(in) })
	pane.Children(func() {
		r.contextSwitch()
		ui.Divider()
		ui.DynamicOn(sg.ctxTab.Get, func(tab string) {
			switch tab {
			case paneNotes:
				r.notesView()
			case paneAIChat:
				r.aiView()
			default:
				r.infoView()
			}
		})
	})
}

func (r *nativeReader) contextSwitch() {
	sg := r.sig()
	ui.Row().Style(s.Padding(spaceGroup, spaceGroup), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
		for _, it := range []struct{ id, icon, label string }{
			{paneInfo, "file-text", "条目信息"},
			{paneNotes, "notebook-pen", "笔记"},
			{paneAIChat, "message-square-text", "问答"},
		} {
			label := tr(it.label)
			on := func() bool { return sg.ctxTab.Get() == it.id }
			ui.ButtonBase().Key("context-"+it.id).Style(ctxTabLook, s.When(on, ctxTabOnLook)).Label(label).Tooltip(label).
				Children(func() {
					ui.Icon(icons.Get(it.icon)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					ui.Text(label).Style(s.FontSize(11))
				}).
				OnClick(r.do(func() { r.setContextTab(it.id) }))
		}
		ui.Spacer()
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

type infoKey struct {
	id   int64
	edit bool
	d    *store.Detail
	msg  string
}

func (r *nativeReader) infoDetail() (*store.Detail, error) {
	if a := r.opts.App; a != nil && r.info != nil && a.ed.target != nil && a.ed.target != r.info && a.ed.target.ID == r.info.ID {
		r.info = a.ed.target
	}
	return r.itemDetail()
}

func (r *nativeReader) infoKey() infoKey {
	d, err := r.infoDetail()
	if err != nil {
		return infoKey{msg: err.Error()}
	}
	if d == nil {
		return infoKey{msg: "没有条目信息"}
	}
	if a := r.opts.App; a != nil && a.canEditItem(d) {
		return infoKey{id: d.ID, edit: true}
	}
	return infoKey{id: d.ID, d: d}
}

func infoSubline(d *store.Detail) string {
	if d == nil {
		return ""
	}
	var sub []string
	if w := creatorSummary(d.Creators); w != "" {
		sub = append(sub, w)
	}
	if y := displayDate(d.Date); len(y) >= 4 {
		sub = append(sub, y[:4])
	}
	sub = append(sub, typeName(d.Type))
	return strings.Join(sub, " · ")
}

func (r *nativeReader) infoView() {
	c := ui.Current()
	sg := r.sig()
	a := r.opts.App
	key := ui.NewMemo(func() infoKey {
		sg.rev.Get()
		return r.infoKey()
	}).Get
	ui.Watch(key, func(k, _ infoKey) {
		if !k.edit {
			return
		}
		if d, err := r.infoDetail(); err == nil && d != nil {
			a.ed.target = d
			a.syncEdit()
		}
	})
	ui.DynamicOn(key, func(k infoKey) {
		if k.msg != "" {
			ui.Text(k.msg).Style(infoMutedLook, s.Padding(spaceGroup, spacePair))
			return
		}
		d := r.info
		if d == nil {
			return
		}
		t := themeSnap(c)
		edit := k.edit
		ui.Column().Style(s.NoShrink(true), s.Padding(spacePair, spaceInset, spaceGroup, spaceInset), s.Gap(spaceTight)).Children(func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
				ui.Icon(icons.ItemType(d.Type)).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.Margin(spaceHair, 0, 0, 0))
				if edit {
					a.editableValue(t, "head", fieldText(d, titleField(d.Type)), valueOpts{label: "条目标题", placeholder: "(无标题)", size: 14.5, bold: true, area: true})
					return
				}
				title := d.Title
				if title == "" {
					title = "(无标题)"
				}
				ui.Text(title).Style(s.FontSize(14.5), s.FontWeight(s.Bold), s.MaxLines(3), s.Grow(1), s.Shrink(1))
			})
			ui.Text(func() string {
				sg.rev.Get()
				cur, _ := r.infoDetail()
				return infoSubline(cur)
			}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			if r.opts.OnShowItem != nil {
				ui.Row().Children(func() {
					ui.ButtonBase().Key("info-locate").Style(s.Padding(spaceHair, spaceGroup), s.Radius(5), s.Gap(spaceTight), s.Align(s.Center), readerHoverBg).
						Label("在文库中显示").Tooltip("在文库中显示").
						Children(func() {
							ui.Icon(icons.Get("search")).Style(infoMutedLook)
							ui.Text("在文库中显示").Style(infoMutedLook)
						}).
						OnClick(func() { r.opts.OnShowItem(k.id) })
				})
			}
		})
		ui.Divider()
		ui.ScrollView().Style(s.Grow(1), s.Padding(spaceHair, spaceInset, spaceInset, spaceInset)).Children(func() {
			ui.Column().Style(s.Gap(spaceTight)).Children(func() {
				if edit {
					a.section(secInfo, "信息", 0, func() { a.infoEdit(t) })
					a.abstractSection(t)
					a.tagSection(t)
					return
				}
				var open func(string)
				if a != nil {
					open = a.openInBrowser
				}
				infoSection("信息", 0, func() { infoGrid(t, d, open, nil) })
				if abs := fieldValue(d.Fields, "abstractNote"); abs != "" {
					infoSection("摘要", 0, func() {
						ui.Text(abs).Style(s.FontSize(12.5), s.LineHeight(1.45)).Selectable()
					})
				}
				if len(d.Tags) > 0 {
					infoSection("标签", len(d.Tags), func() {
						a.tagChips(t, d.Tags)
					})
				}
			})
		})
		if edit {
			a.typeDialog()
			a.tagClearDialog()
		}
	})
}

func infoSection(title string, count int, body func()) {
	ui.Row().Style(s.Padding(spaceGroup, 0, spaceGroup, 0), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.FontWeight(s.Bold), s.FontSize(12.5))
		if count > 0 {
			ui.Text(fmt.Sprint(count)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		}
	})
	ui.Column().Style(s.Gap(spaceTight), s.Padding(0, 0, spaceGroup, 0)).Children(body)
	ui.Divider()
}
