package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

func trItemKey(id int64, kind string) string {
	return fmt.Sprintf("%d:%s", id, kind)
}

func trMiniButton(label func() string, busy func() bool) ui.Element {
	b := ui.ButtonBase().Style(s.Padding(spaceTight), s.Radius(4), hoverFade(s.Background(s.Palette.SurfaceHover)))
	ui.Effect(func() { b.Label(label()).Tooltip(label()) })
	b.Children(func() {
		ui.Show(busy, func() {
			ui.Text("…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.Icon(icons.Get("globe")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	})
	return b
}

func (a *App) translateOnNow() bool {
	a.sig().prefsRev.Get()
	return a.translateOn()
}

func (a *App) trExtraNow(id int64, field string) string {
	d := a.sig().detail.Get()
	if d == nil || d.ID != id {
		d = a.currentDetail(id)
	}
	if d == nil {
		return ""
	}
	return extraValue(fieldValue(d.Fields, "extra"), field)
}

func (a *App) trItemButton(id int64, kind, field, first, again string) {
	ui.Show(a.translateOnNow, func() {
		label := func() string {
			if a.trExtraNow(id, field) != "" {
				return tr(again)
			}
			return tr(first)
		}
		busy := func() bool {
			a.trSig().busyRev.Get()
			return a.trItemBusy(trItemKey(id, kind))
		}
		trMiniButton(label, busy).OnClick(func() { a.trTranslateItemField(id, kind) })
	})
}

func (a *App) trTitleButton(id int64, _ bool) {
	a.trItemButton(id, "title", extraTitleTr, "翻译标题", "重新翻译标题")
}

func (a *App) trAbstractButton(id int64, _ bool) {
	a.trItemButton(id, "abstract", extraAbsTr, "翻译摘要", "重新翻译摘要")
}

func (a *App) trTitleLine(t *ui.Theme, d *store.Detail) {
	a.trTranslationLine(d.ID, extraTitleTr, "标题", 4, 0)
}

func (a *App) trAbstractLine(t *ui.Theme, d *store.Detail) {
	a.trTranslationLine(d.ID, extraAbsTr, "摘要", 8, 4)
}

func (a *App) trTranslationLine(id int64, field, name string, lines int, top float32) {
	ui.DynamicOn(func() string { return a.trExtraNow(id, field) }, func(text string) {
		if text == "" {
			return
		}
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Start), s.Margin(top, 0, 0, spaceTight)).Children(func() {
			ui.Text(text).Selectable().Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted),
				s.LineHeight(1.45), s.MaxLines(lines), s.Grow(1), s.Shrink(1))
			ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
				barTextButton(tr("编辑")).OnClick(func() { a.trOpenEdit(id, field, tr(name)) })
				barTextButton(tr("清除")).OnClick(func() { a.trClearTranslation(id, field, tr(name)) })
			})
		})
	})
}

type trEditState struct {
	id    int64
	field string
	label string
}

func (a *App) trOpenEdit(id int64, field, label string) {
	d, err := a.st.Detail(id)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	g := a.trSig()
	a.langtr.edit = trEditState{id: id, field: field, label: label}
	g.editText.Set(extraValue(fieldValue(d.Fields, "extra"), field))
	g.editMsg.Set("")
	g.editOpen.Set(true)
}

func (a *App) trClearTranslation(id int64, field, label string) {
	if err := a.saveItemExtra(id, field, ""); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.refreshItem(id)
	a.setStatus(trf("%s译文已清除", label))
}

func (a *App) trEditDialog() {
	g := a.trSig()
	marginModal(g.editOpen, func() {
		e := a.langtr.edit
		ui.Column().Style(s.Width(440), s.Gap(spaceGroup)).Children(func() {
			ui.Text(trf("编辑%s译文", e.label)).Style(s.FontWeight(700))
			ui.TextArea(g.editText).Lines(3, 10).AutoFocus().Label(trf("%s译文", e.label))
			ui.Show(func() bool { return g.editMsg.Get() != "" }, func() {
				ui.Text(g.editMsg).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
				ui.Button(tr("取消")).OnClick(func() { g.editOpen.Set(false) })
				ui.Button(tr("保存")).OnClick(func() {
					if err := a.saveItemExtra(e.id, e.field, g.editText.Peek()); err != nil {
						g.editMsg.Set(err.Error())
						return
					}
					g.editOpen.Set(false)
					a.refreshItem(e.id)
					a.setStatus(trf("%s译文已保存", e.label))
				})
			})
		})
	})
}

func (a *App) trMenuVisible(ids []int64) bool {
	return len(a.regularIDs(ids)) > 0
}

func (a *App) trMenuLabel(ids []int64, withAbstract bool) string {
	label := tr("翻译标题")
	if withAbstract {
		label = tr("翻译标题和摘要")
	}
	if len(a.regularIDs(ids)) > 1 {
		label += tr("（批量）")
	}
	return label
}

func columnTitleTranslation(extra string) string {
	return titleTranslation(extra)
}
