package app

import (
	"encoding/json"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/bibfields"
)

const (
	prefHiddenCiteFields = "cite.hiddenFields"

	bibFieldsAll    = "全部字段"
	bibFieldsCore   = "仅核心字段"
	bibFieldsCustom = "自定义"
	bibFieldsByType = "按类型自定义"
)

var citeFieldChoices = []struct{ label, variable string }{
	{"DOI", "DOI"},
	{"网址", "URL"},
}

var bibFieldChoices = []struct{ label, names string }{
	{"DOI", "doi"},
	{"网址", "url"},
	{"摘要", "abstract"},
	{"关键词", "keywords"},
	{"ISBN / ISSN", "isbn,issn"},
	{"语言", "language,langid"},
}

func (a *App) hiddenCiteFieldsByStyle() map[string][]string {
	saved := map[string][]string{}
	if json.Unmarshal([]byte(a.st.Pref(prefHiddenCiteFields, "{}")), &saved) != nil || saved == nil {
		return map[string][]string{}
	}
	return saved
}

func (a *App) hiddenCiteFields(styleID string) []string {
	return a.hiddenCiteFieldsByStyle()[styleID]
}

func (a *App) setCiteFieldHidden(styleID, variable string, hidden bool) error {
	saved := a.hiddenCiteFieldsByStyle()
	names := slices.DeleteFunc(saved[styleID], func(name string) bool { return name == variable })
	if hidden {
		names = append(names, variable)
	}
	if saved[styleID] = names; len(names) == 0 {
		delete(saved, styleID)
	}
	raw, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return a.st.SetPref(prefHiddenCiteFields, string(raw))
}

type bibFieldPicker struct {
	shown  *ui.Signal[string]
	checks []*ui.Signal[bool]
	change func(omit string)
}

func newBibFieldPicker(omit string, change func(omit string)) *bibFieldPicker {
	p := &bibFieldPicker{change: change}
	omitted := bibfields.Omit(omit)
	kept := 0
	for _, choice := range bibFieldChoices {
		on := !omitted[strings.Split(choice.names, ",")[0]]
		if on {
			kept++
		}
		p.checks = append(p.checks, ui.NewSignal(on))
	}
	mode := bibFieldsCustom
	switch kept {
	case len(bibFieldChoices):
		mode = bibFieldsAll
	case 0:
		mode = bibFieldsCore
	}
	if omit == bibfields.ByType {
		mode = bibFieldsByType
	}
	p.shown = ui.NewSignal(tr(mode))
	return p
}

func (p *bibFieldPicker) custom() bool { return p.shown.Get() == tr(bibFieldsCustom) }

func (p *bibFieldPicker) byType() bool { return p.shown.Get() == tr(bibFieldsByType) }

func (p *bibFieldPicker) notify() {
	if p.shown.Peek() == tr(bibFieldsByType) {
		p.change(bibfields.ByType)
		return
	}
	var omitted []string
	for i, choice := range bibFieldChoices {
		if !p.checks[i].Peek() {
			omitted = append(omitted, choice.names)
		}
	}
	p.change(strings.Join(omitted, ","))
}

func (p *bibFieldPicker) selectBox() ui.Element {
	return marginSelect(p.shown, []string{tr(bibFieldsAll), tr(bibFieldsCore), tr(bibFieldsCustom), tr(bibFieldsByType)}).
		Label(tr("导出字段")).
		OnChange(func() {
			if mode := p.shown.Peek(); mode == tr(bibFieldsAll) || mode == tr(bibFieldsCore) {
				for _, check := range p.checks {
					check.Set(mode == tr(bibFieldsAll))
				}
			}
			p.notify()
		})
}

func (p *bibFieldPicker) grid() {
	const columns = 3
	ui.Column().Style(s.Width(s.Fill), s.Gap(spacePair)).Children(func() {
		for start := 0; start < len(bibFieldChoices); start += columns {
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
				for i := start; i < min(start+columns, len(bibFieldChoices)); i++ {
					ui.Row().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						ui.Checkbox(p.checks[i], tr(bibFieldChoices[i].label)).Style(s.FontSize(12.5)).OnChange(p.notify)
					})
				}
			})
		}
	})
}

func (a *App) createBibFieldsRow(labelW float32) {
	d := &a.bib
	bs := d.sig()
	ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center), s.MinHeight(spaceSection)).Children(func() {
		ui.Box().Style(s.Width(labelW), s.NoShrink(true)).Children(func() {
			ui.Text(tr("显示字段")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.DynamicOn(bs.style.Get, func(style string) {
			styleID := d.styleIDs[style]
			hidden := a.hiddenCiteFields(styleID)
			ui.Row().Style(s.Gap(spaceInset), s.Align(s.Center), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
				for _, choice := range citeFieldChoices {
					on := ui.NewSignal(!slices.Contains(hidden, choice.variable))
					ui.Checkbox(on, tr(choice.label)).Key("bib-field-" + choice.variable).Style(s.FontSize(12.5)).OnChange(func() {
						if err := a.setCiteFieldHidden(styleID, choice.variable, !on.Peek()); err != nil {
							a.setStatus(err.Error())
							return
						}
						a.refreshCreateBibPreview()
					})
				}
				ui.Text(tr("随当前样式保存")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
		})
	})
}
