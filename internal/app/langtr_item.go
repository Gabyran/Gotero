//go:build mygo_v0_pending

package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

func trItemKey(id int64, kind string) string {
	return fmt.Sprintf("%d:%s", id, kind)
}

func trMiniButton(c *ui.Context, label string, busy bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Padding(3).Radius(4).Label(label).Tooltip(label)
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		if busy {
			ui.Text(c, "…").FontSize(11).TextColor(t.TextMuted)
			return
		}
		ui.Icon(c, icons.Get("globe")).FontSize(12).TextColor(t.TextMuted)
	})
	return b
}

func (a *App) trTitleButton(c *ui.Context, id int64, has bool) {
	if !a.translateOn() {
		return
	}
	label := tr("翻译标题")
	if has {
		label = tr("重新翻译标题")
	}
	if trMiniButton(c, label, a.trItemBusy(trItemKey(id, "title"))).Clicked() {
		a.trTranslateItemField(id, "title")
	}
}

func (a *App) trAbstractButton(c *ui.Context, id int64, has bool) {
	if !a.translateOn() {
		return
	}
	label := tr("翻译摘要")
	if has {
		label = tr("重新翻译摘要")
	}
	if trMiniButton(c, label, a.trItemBusy(trItemKey(id, "abstract"))).Clicked() {
		a.trTranslateItemField(id, "abstract")
	}
}

func (a *App) trTitleLine(c *ui.Context, t *ui.Theme, d *store.Detail) {
	v := titleTranslation(fieldValue(d.Fields, "extra"))
	if v == "" {
		return
	}
	a.trTranslationLine(c, t, d, v, extraTitleTr, tr("标题"), 4, 0)
}

func (a *App) trAbstractLine(c *ui.Context, t *ui.Theme, d *store.Detail) {
	v := abstractTranslation(fieldValue(d.Fields, "extra"))
	if v == "" {
		return
	}
	a.trTranslationLine(c, t, d, v, extraAbsTr, tr("摘要"), 8, 4)
}

func (a *App) trTranslationLine(c *ui.Context, t *ui.Theme, d *store.Detail, text, field, label string, lines int, top float32) {
	ui.Row(c).Gap(6).AlignItems(ui.Start).Margin(top, 0, 0, 4).Children(func() {
		ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).LineHeight(1.45).Selectable().MaxLines(lines).Grow(1).Shrink(1)
		ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
			if barTextButton(c, tr("编辑")).Clicked() {
				a.trOpenEdit(d.ID, field, label)
			}
			if barTextButton(c, tr("清除")).Clicked() {
				a.trClearTranslation(d.ID, field, label)
			}
		})
	})
}

type trEditState struct {
	open  bool
	id    int64
	field string
	label string
	text  string
	msg   string
}

func (a *App) trOpenEdit(id int64, field, label string) {
	d, err := a.st.Detail(id)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.langtr.edit = trEditState{
		open:  true,
		id:    id,
		field: field,
		label: label,
		text:  extraValue(fieldValue(d.Fields, "extra"), field),
	}
}

func (a *App) trClearTranslation(id int64, field, label string) {
	if err := a.saveItemExtra(id, field, ""); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.refreshItem(id)
	a.setStatus(trf("%s译文已清除", label))
}

func (a *App) trEditDialog(c *ui.Context) {
	e := &a.langtr.edit
	if !e.open {
		return
	}
	marginModal(c, &e.open, func() {
		ui.Column(c).Width(440).Gap(8).Children(func() {
			ui.Text(c, trf("编辑%s译文", e.label)).Bold()
			ui.TextArea(c, &e.text).Lines(3, 10).AutoFocus().Label(trf("%s译文", e.label))
			if e.msg != "" {
				ui.Text(c, e.msg).FontSize(11).TextColor(c.Theme().Danger)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, tr("取消")).Clicked() {
					e.open = false
				}
				if ui.Button(c, tr("保存")).Clicked() {
					if err := a.saveItemExtra(e.id, e.field, e.text); err != nil {
						e.msg = err.Error()
						return
					}
					e.open = false
					a.refreshItem(e.id)
					a.setStatus(trf("%s译文已保存", e.label))
				}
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
