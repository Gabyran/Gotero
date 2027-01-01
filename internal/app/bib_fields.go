package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/bibfields"
	"gotero/internal/i18n"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/bibtex"
)

const (
	bibFieldsWindowWidth  = 760
	bibFieldsWindowHeight = 600
	bibFieldsCodeFont     = "SF Mono, Menlo, Consolas, monospace"
	bibFieldsColumns      = 3
)

var bibFieldNames = map[string]string{
	"author":      "作者",
	"title":       "标题",
	"journal":     "期刊名",
	"booktitle":   "书名",
	"year":        "年份",
	"volume":      "卷",
	"number":      "期号",
	"pages":       "页码",
	"month":       "月份",
	"doi":         "DOI",
	"isbn":        "ISBN",
	"issn":        "ISSN",
	"url":         "网址",
	"abstract":    "摘要",
	"keywords":    "关键词",
	"language":    "语言",
	"address":     "出版地",
	"editor":      "编者",
	"series":      "丛书",
	"publisher":   "出版社",
	"school":      "学校",
	"institution": "机构",

	bibfields.Others: "其余字段",
}

var bibFieldNamesByType = map[string]map[string]string{
	"conferencePaper": {"address": "会议地点", "booktitle": "论文集", "number": "编号"},
	"book":            {"number": "丛书号"},
	"bookSection":     {"number": "丛书号"},
	"thesis":          {"address": "地点"},
	"report":          {"address": "地点", "number": "报告编号"},
}

type bibFieldGroup struct {
	bibfields.Group
	checks []*ui.Signal[bool]
}

type bibFieldsEditor struct {
	groups []bibFieldGroup
	shown  *ui.Signal[string]
	win    *mygo.Window
}

func bibFieldLabel(group, name string) string {
	label, ok := bibFieldNamesByType[group][name]
	if !ok {
		label = bibFieldNames[name]
	}
	return trCtx("bib", label)
}

func bibFieldGroupLabel(id string) string {
	if label := typeName(id); label != id {
		return label
	}
	return tr("其他类型")
}

func (a *App) savedBibFields() bibfields.Profile {
	return bibfields.ParseProfile(a.st.Pref(bibfields.PrefKey, ""))
}

func (a *App) bibFieldsSummary() string {
	a.imp.sig(a).fieldsRev.Get()
	profile := a.savedBibFields()
	count := func(id string) string {
		if _, chosen := profile[id]; !chosen {
			return tr("全部")
		}
		for _, group := range bibfields.Groups() {
			if group.ID == id {
				return trf("%d 个", group.Count(profile))
			}
		}
		return ""
	}
	return trf("%s %s，%s %s", typeName("journalArticle"), count("journalArticle"), typeName("conferencePaper"), count("conferencePaper"))
}

func newBibFieldsEditor(profile bibfields.Profile) *bibFieldsEditor {
	d := &bibFieldsEditor{}
	for _, group := range bibfields.Groups() {
		g := bibFieldGroup{Group: group}
		for _, name := range group.Optional {
			g.checks = append(g.checks, ui.NewSignal(profile.Keeps(group, name)))
		}
		d.groups = append(d.groups, g)
	}
	d.shown = ui.NewSignal(d.groups[0].ID)
	return d
}

func (d *bibFieldsEditor) group(id string) bibFieldGroup {
	for _, group := range d.groups {
		if group.ID == id {
			return group
		}
	}
	return d.groups[0]
}

func (d *bibFieldsEditor) set(profile bibfields.Profile) {
	for _, group := range d.groups {
		for i, name := range group.Optional {
			group.checks[i].Set(profile.Keeps(group.Group, name))
		}
	}
}

func (d *bibFieldsEditor) profile() bibfields.Profile {
	profile := bibfields.Profile{}
	for _, group := range d.groups {
		kept := []string{}
		for i, name := range group.Optional {
			if group.checks[i].Get() {
				kept = append(kept, name)
			}
		}
		if len(kept) < len(group.Optional) {
			profile[group.ID] = kept
		}
	}
	return profile
}

func (g bibFieldGroup) count() string {
	kept := len(g.Required)
	all := true
	for _, check := range g.checks {
		if check.Get() {
			kept++
		} else {
			all = false
		}
	}
	if all {
		return tr("全部")
	}
	return trf("%d", kept)
}

func (d *bibFieldsEditor) preview() []ui.Span {
	sample, ok := bibFieldSamples[d.shown.Get()]
	if !ok {
		return nil
	}
	text, err := bibtex.ExportFormat(native.ExportInput{Items: []translate.Item{sample}, Options: map[string]any{"omitFields": d.profile().String()}})
	if err != nil {
		return nil
	}
	text = strings.ReplaceAll(strings.TrimSpace(text), "\t", "  ")
	var spans []ui.Span
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			spans = append(spans, ui.Span{Text: "\n"})
		}
		name, value, isField := strings.Cut(line, " = ")
		if !isField {
			spans = append(spans, ui.Span{Text: line})
			continue
		}
		spans = append(spans, ui.Span{Text: name, Style: s.TextColor(s.Palette.Accent)}, ui.Span{Text: " = " + value})
	}
	return spans
}

func (a *App) openBibFields() {
	if d := a.imp.fields; d != nil {
		if d.win != nil {
			d.win.Focus()
		}
		return
	}
	d := newBibFieldsEditor(a.savedBibFields())
	a.imp.fields = d
	bumpRev(a.imp.sig(a).fieldsRev)
	if a.win == nil && a.settingsWin == nil {
		return
	}
	d.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr(".bib 字段"),
		Width:     bibFieldsWindowWidth,
		Height:    bibFieldsWindowHeight,
		MinWidth:  bibFieldsWindowWidth,
		MinHeight: 460,
		Content:   ui.View(a.bibFieldsView),
	})
	d.win.OnClosed(func() {
		if a.imp.fields == d {
			a.imp.fields = nil
		}
	})
	d.win.Show()
	d.win.Focus()
}

func (a *App) closeBibFields() {
	d := a.imp.fields
	if d == nil {
		return
	}
	a.imp.fields = nil
	bumpRev(a.imp.sig(a).fieldsRev)
	if d.win != nil {
		d.win.Close()
	}
}

func (a *App) saveBibFields(d *bibFieldsEditor) {
	if err := a.st.SetPref(bibfields.PrefKey, d.profile().String()); err != nil {
		a.setStatus(err.Error())
		return
	}
	if a.autobib != nil {
		a.autobib.Kick()
	}
	a.closeBibFields()
}

func (a *App) bibFieldsView() {
	a.useTheme()
	a.langScope(func() {
		ui.DynamicOn(a.imp.sig(a).fieldsRev.Get, func(int) {
			d := a.imp.fields
			if d == nil {
				return
			}
			ui.Shortcut(0, ui.KeyEscape, a.closeBibFields)
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
				bibFieldsHeader()
				ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
					d.typeList()
					ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill), s.Padding(spaceInset, spaceEdge), s.Gap(spaceGroup)).Children(func() {
						ui.DynamicOn(d.shown.Get, func(id string) { a.bibFieldsCard(d.group(id)) })
						ui.Text(tr("预览")).Style(s.FontSize(12), s.FontWeight(600), s.LineHeight(1.33), s.TextColor(s.Palette.TextMuted), s.Padding(spaceGroup, spaceTight, 0, spaceTight))
						ui.Box().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(spacePair, spaceInset), s.NoShrink(true)).Children(func() {
							ui.Spans(d.preview).Style(s.Font(bibFieldsCodeFont), s.FontSize(11.5), s.LineHeight(1.6), s.TextColor(marginStyle.InkSecondary), s.Width(s.Fill))
						})
					})
				})
				a.bibFieldsFooter(d)
			})
		})
	})
}

func bibFieldsTypesWidth() float32 {
	if i18n.Current() == i18n.EnUS {
		return 168
	}
	return 148
}

func bibFieldsHeader() {
	ui.Column().Style(
		s.Width(s.Fill), s.NoShrink(true), s.Padding(spaceInset, spaceEdge), s.Gap(spaceTight),
		s.BorderWidth(s.Edges{Bottom: 1}), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		ui.Text(tr(".bib 字段")).Style(s.Font(settingsTitleFont), s.FontSize(19), s.FontWeight(600), s.LineHeight(1.3), s.TextColor(s.Palette.Text))
		ui.Text(tr("每种文献类型写哪些字段，导出和自动导出都照这个来。")).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
	})
}

func (d *bibFieldsEditor) typeList() {
	ui.Column().Style(
		s.Width(bibFieldsTypesWidth()), s.Height(s.Fill), s.NoShrink(true), s.Padding(spacePair, spaceGroup), s.Background(marginStyle.Margin),
		s.BorderWidth(s.Edges{Right: 1}), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		for _, group := range d.groups {
			on := func() bool { return d.shown.Get() == group.ID }
			ui.RadioBase(d.shown, group.ID).Key("bib-type-"+group.ID).Label(bibFieldGroupLabel(group.ID)).Style(
				s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(28), s.NoShrink(true), s.Padding(0, spaceGroup), s.Gap(spaceGroup), s.Radius(8),
				s.Align(s.Center), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Cursor(s.CursorPointer),
				s.When(on, s.Background(s.Palette.Surface), s.BorderColor(marginStyle.Separator)),
				s.When(func() bool { return !on() }, s.Hover(s.Background(marginStyle.Fill))),
			).Children(func() {
				ui.Text(bibFieldGroupLabel(group.ID)).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
					s.FontWeight(func() s.Weight {
						if on() {
							return 500
						}
						return 400
					}))
				ui.Text(group.count).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
			})
		}
	})
}

func bibFieldCode(name string) ui.Element {
	return ui.Text(name).Style(s.Font(bibFieldsCodeFont), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
}

func (a *App) bibFieldsCard(group bibFieldGroup) {
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.GapX(spaceInset), s.GapY(spaceTight), s.Wrap(true), s.Align(s.Center), s.MinHeight(40)).Children(func() {
			ui.Text(tr("必填")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
			for _, name := range group.Required {
				ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(bibFieldLabel(group.ID, name)).Style(s.FontSize(12.5), s.SingleLine(true))
					bibFieldCode(name)
				})
			}
		})
		a.settingsRowSep()
		ui.Column().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spacePair)).Children(func() {
			for row := range slices.Chunk(indexes(len(group.Optional)), bibFieldsColumns) {
				ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
					for column := range bibFieldsColumns {
						ui.Row().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
							if column >= len(row) {
								return
							}
							name := group.Optional[row[column]]
							ui.Checkbox(group.checks[row[column]], bibFieldLabel(group.ID, name)).Key("bib-field-"+name).Style(s.FontSize(12.5), s.NoShrink(true))
							if name != bibfields.Others {
								bibFieldCode(name)
							}
						})
					}
				})
			}
		})
	})
}

func indexes(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func (a *App) bibFieldsFooter(d *bibFieldsEditor) {
	ui.Row().Style(
		s.Width(s.Fill), s.NoShrink(true), s.Padding(spacePair, spaceEdge), s.Gap(spaceGroup), s.Align(s.Center),
		s.BorderWidth(s.Edges{Top: 1}), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		ui.Button(tr("恢复默认")).OnClick(func() { d.set(bibfields.DefaultProfile()) })
		ui.Spacer()
		ui.Button(tr("取消")).OnClick(a.closeBibFields)
		ui.PrimaryButton(tr("完成")).OnClick(func() { a.saveBibFields(d) })
	})
}
