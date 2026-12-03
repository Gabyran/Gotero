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
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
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
	label := "翻译标题"
	if has {
		label = "重新翻译标题"
	}
	if trMiniButton(c, label, a.trItemBusy(trItemKey(id, "title"))).Clicked() {
		a.trTranslateItemField(id, "title")
	}
}

func (a *App) trAbstractButton(c *ui.Context, id int64, has bool) {
	label := "翻译摘要"
	if has {
		label = "重新翻译摘要"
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
	a.trTranslationLine(c, t, d, v, extraTitleTr, "标题", 4, 0)
}

func (a *App) trAbstractLine(c *ui.Context, t *ui.Theme, d *store.Detail) {
	v := abstractTranslation(fieldValue(d.Fields, "extra"))
	if v == "" {
		return
	}
	a.trTranslationLine(c, t, d, v, extraAbsTr, "摘要", 8, 4)
}

func (a *App) trTranslationLine(c *ui.Context, t *ui.Theme, d *store.Detail, text, field, label string, lines int, top float32) {
	ui.Row(c).Gap(6).AlignItems(ui.Start).Margin(top, 0, 0, 4).Children(func() {
		ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).LineHeight(1.45).Selectable().MaxLines(lines).Grow(1).Shrink(1)
		ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
			if barTextButton(c, "编辑").Clicked() {
				a.trOpenEdit(d.ID, field, label)
			}
			if barTextButton(c, "清除").Clicked() {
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
	a.setStatus(label + "译文已清除")
}

func (a *App) trEditDialog(c *ui.Context) {
	e := &a.langtr.edit
	if !e.open {
		return
	}
	ui.Modal(c, &e.open, func() {
		ui.Column(c).Width(440).Gap(8).Children(func() {
			ui.Text(c, "编辑"+e.label+"译文").Bold()
			ui.TextArea(c, &e.text).Lines(3, 10).AutoFocus().Label(e.label + "译文")
			if e.msg != "" {
				ui.Text(c, e.msg).FontSize(11).TextColor(c.Theme().Danger)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					e.open = false
				}
				if ui.Button(c, "保存").Clicked() {
					if err := a.saveItemExtra(e.id, e.field, e.text); err != nil {
						e.msg = err.Error()
						return
					}
					e.open = false
					a.refreshItem(e.id)
					a.setStatus(e.label + "译文已保存")
				}
			})
		})
	})
}

func (a *App) trMenuVisible(ids []int64) bool {
	return len(a.regularIDs(ids)) > 0
}

func (a *App) trMenuLabel(ids []int64, withAbstract bool) string {
	label := "翻译标题"
	if withAbstract {
		label = "翻译标题和摘要"
	}
	if len(a.regularIDs(ids)) > 1 {
		label += "（批量）"
	}
	return label
}

func columnTitleTranslation(extra string) string {
	return titleTranslation(extra)
}
