package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/itemdata"
	"gotero/internal/store"
)

func titleCaseLocalText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

func titleTransformFieldForKey(key string, d *store.Detail) string {
	if d == nil {
		return ""
	}
	var field string
	switch {
	case key == "head":
		if d.Type == "attachment" {
			return ""
		}
		field = titleField(d.Type)
	case strings.HasPrefix(key, "f:"):
		field = key[2:]
	default:
		return ""
	}
	if !itemdata.IsTitleTransformField(field) {
		return ""
	}
	return field
}

func (a *App) attachTitleCaseMenu(el ui.Element, key string) {
	if key != "head" && !strings.HasPrefix(key, "f:") {
		return
	}
	if strings.HasPrefix(key, "f:") && !itemdata.IsTitleTransformField(key[2:]) {
		return
	}
	if key == "head" {
		d := a.editTarget()
		if titleTransformFieldForKey(key, d) == "" {
			return
		}
	}
	el.PopoverMenu(func(m *ui.Menu) {
		a.buildTitleCaseMenu(m, key)
	})
}

func (a *App) buildTitleCaseMenu(m *ui.Menu, key string) {
	d := a.editTarget()
	field := titleTransformFieldForKey(key, d)
	if field == "" {
		return
	}
	empty := strings.TrimSpace(fieldText(d, field)) == ""
	m.Item(titleCaseLocalText("转换为标题大小写", "Title Case")).
		Disabled(empty).
		OnClick(func() {
			a.applyTitleCaseTransform(key, itemdata.ToTitleCase)
		})
	m.Item(titleCaseLocalText("转换为句首大写", "Sentence case")).
		Disabled(empty).
		OnClick(func() {
			a.applyTitleCaseTransform(key, itemdata.ToSentenceCase)
		})
}

func (a *App) applyTitleCaseTransform(key string, transform func(string) string) {
	if a.ed.key != "" {
		a.commitEdit(false)
	}
	d := a.editTarget()
	field := titleTransformFieldForKey(key, d)
	if field == "" {
		return
	}
	cur := fieldText(d, field)
	if strings.TrimSpace(cur) == "" {
		return
	}
	a.saveField(d.ID, field, transform(cur))
}
