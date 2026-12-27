package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

type readerThemeState struct {
	list    []reader.CustomTheme
	open    bool
	editing bool
	id      string
	label   string
	bg      style.Color
	fg      style.Color
	invert  bool
}

func (r *nativeReader) loadCustomThemes() {
	if r.opts.CustomThemes == nil {
		return
	}
	r.themes.list = r.opts.CustomThemes()
}

func (r *nativeReader) customTheme(id string) (reader.CustomTheme, bool) {
	for _, t := range r.themes.list {
		if t.ID == id {
			return t, true
		}
	}
	return reader.CustomTheme{}, false
}

func (r *nativeReader) themeDef(id string) (readerThemeDef, bool) {
	if def, ok := readerThemeLookup(id); ok {
		return def, true
	}
	if t, ok := r.customTheme(id); ok {
		return customThemeDef(t), true
	}
	return readerThemeDef{}, false
}

func customThemeDef(t reader.CustomTheme) readerThemeDef {
	bg, ok := themeRGB(t.Background)
	if !ok {
		bg = [3]uint8{255, 255, 255}
	}
	fg, ok := themeRGB(t.Foreground)
	if !ok {
		fg = [3]uint8{0, 0, 0}
	}
	return readerThemeDef{id: t.ID, label: t.Label, bg: bg, fg: fg, invert: t.InvertImages, dark: luma(bg) < luma(fg)}
}

func themeRGB(s string) ([3]uint8, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return [3]uint8{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return [3]uint8{}, false
	}
	return [3]uint8{uint8(v >> 16), uint8(v >> 8), uint8(v)}, true
}

func themeHex(c [3]uint8) string {
	const digits = "0123456789ABCDEF"
	out := []byte{'#', 0, 0, 0, 0, 0, 0}
	for i, v := range c {
		out[1+i*2] = digits[v>>4]
		out[2+i*2] = digits[v&15]
	}
	return string(out)
}

func themeRGBOf(c style.Color) [3]uint8 {
	return [3]uint8{c.R, c.G, c.B}
}

func themeUIColor(s string, fallback style.Color) style.Color {
	c, ok := themeRGB(s)
	if !ok {
		return fallback
	}
	return style.RGB(c[0], c[1], c[2])
}

func samePageTheme(a, b *pdfapi.PageTheme) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Background == b.Background && a.Foreground == b.Foreground && a.InvertImages == b.InvertImages
}

func (r *nativeReader) chooseTheme(id string, dark bool) {
	if r.paperDoc != "" {
		r.paperDoc = ""
		r.saveState()
	}
	r.setThemePref(prefReaderPaper, paperAuto)
	if dark {
		r.setThemePref(prefReaderDarkTheme, id)
	} else {
		r.setThemePref(prefReaderLightTheme, id)
	}
	r.setPageTheme(id, dark)
}

func (r *nativeReader) saveCustomThemes(list []reader.CustomTheme) {
	r.themes.list = list
	if r.opts.SetCustomThemes != nil {
		_ = r.opts.SetCustomThemes(list)
	}
	if cur := r.themePref(prefReaderLightTheme, ""); strings.HasPrefix(cur, "custom") && !r.hasCustomTheme(cur) {
		r.setThemePref(prefReaderLightTheme, "")
	}
	if cur := r.themePref(prefReaderDarkTheme, "dark"); strings.HasPrefix(cur, "custom") && !r.hasCustomTheme(cur) {
		r.setThemePref(prefReaderDarkTheme, "dark")
	}
	r.syncPageTheme(r.pageDark)
}

func (r *nativeReader) hasCustomTheme(id string) bool {
	_, ok := r.customTheme(id)
	return ok
}

func (r *nativeReader) deleteCustomTheme(id string) {
	list := make([]reader.CustomTheme, 0, len(r.themes.list))
	for _, t := range r.themes.list {
		if t.ID != id {
			list = append(list, t)
		}
	}
	r.saveCustomThemes(list)
}

func (r *nativeReader) openThemeEditor(id string) {
	s := &r.themes
	s.open = false
	s.id = id
	if t, ok := r.customTheme(id); ok {
		s.label = t.Label
		s.bg = themeUIColor(t.Background, style.RGB(255, 255, 255))
		s.fg = themeUIColor(t.Foreground, style.RGB(0, 0, 0))
		s.invert = t.InvertImages
	} else {
		s.label = ""
		s.bg, s.fg, s.invert = style.RGB(255, 255, 255), style.RGB(0, 0, 0), false
		if def, ok := r.themeDef(r.themeID); ok && r.themeID != "" {
			s.bg = style.RGB(def.bg[0], def.bg[1], def.bg[2])
			s.fg = style.RGB(def.fg[0], def.fg[1], def.fg[2])
			s.invert = def.invert
		}
	}
	s.editing = true
}

func (r *nativeReader) saveThemeEditor() {
	s := &r.themes
	label := strings.TrimSpace(s.label)
	if label == "" {
		return
	}
	t := reader.CustomTheme{
		ID:           s.id,
		Label:        label,
		Background:   themeHex(themeRGBOf(s.bg)),
		Foreground:   themeHex(themeRGBOf(s.fg)),
		InvertImages: s.invert,
	}
	if t.ID == "" {
		t.ID = reader.NextCustomThemeID(r.themes.list)
	}
	list := make([]reader.CustomTheme, 0, len(r.themes.list)+1)
	replaced := false
	for _, cur := range r.themes.list {
		if cur.ID == t.ID {
			list = append(list, t)
			replaced = true
			continue
		}
		list = append(list, cur)
	}
	if !replaced {
		list = append(list, t)
	}
	s.editing = false
	r.saveCustomThemes(list)
}

func (r *nativeReader) openThemePanel(dark bool) {
	r.themes.open = true
	r.loadCustomThemes()
	r.syncPageTheme(dark)
}

func (r *nativeReader) currentThemeDisplayName() string {
	pid := r.paperID()
	if pid != "" && pid != paperAuto {
		if pid == "white" {
			return tr("纸白")
		}
		if def, ok := paperThemeDef(pid); ok {
			return tr(def.label)
		}
	}
	if r.themeID == "" {
		return tr("纸白")
	}
	if def, ok := r.themeDef(r.themeID); ok {
		return tr(def.label)
	}
	return tr("纸白")
}

func (r *nativeReader) themeOverlays(anchor ui.Element) {
	marginPopover(anchor, bind(r, &r.themes.open), r.themePanel)
	r.themeEditor()
	r.paperColorDialog()
}

func (r *nativeReader) themeMenu() {
	c := ui.Current()
	btn := ui.Button("").Key("reader-theme").Label(tr("主题")).Tooltip(tr("主题")).Style(style.Padding(spaceHair, spaceTight), style.Radius(4), readerHoverBg)
	btn.Children(func() {
		ui.Icon(icons.Get("palette")).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
	})
	btn.OnClick(r.do(func() {
		if r.themes.open {
			r.themes.open = false
			return
		}
		r.openThemePanel(c.Theme().Dark)
	}))
	r.themeOverlays(btn)
}

var themeSwatchLook = style.Of(
	style.Width(70), style.Height(32), style.Radius(6), style.Align(style.Center), style.Justify(style.Center),
	style.BorderWidth(1), style.BorderColor(style.Palette.Border),
)

func (r *nativeReader) themePanel() {
	sg := r.sig()
	c := ui.Current()
	ui.Column().Style(style.Width(260), style.Gap(spaceGroup)).Children(func() {
		ui.DynamicOn(func() bool { return c.Theme().Dark }, func(dark bool) {
			r.paperRow(dark)
		})
		ui.Divider()
		ui.Text(tr("更多主题")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		ui.Row().Style(style.Width(260), style.Wrap(true), style.Gap(spaceGroup)).Children(func() {
			for _, def := range readerThemeDefs {
				r.themeSwatch(def, false)
			}
			ui.For(func() []reader.CustomTheme {
				sg.rev.Get()
				return r.themes.list
			}, func(ct reader.CustomTheme) string { return ct.ID }, func(ct reader.CustomTheme) {
				r.themeSwatch(customThemeDef(ct), true)
			})
			ui.Button("").Key("reader-theme-add").Label(tr("新增主题")).Tooltip(tr("新增主题")).
				Style(style.Width(70), style.Height(32), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), readerHoverBg).
				Children(func() {
					ui.Icon(icons.Get("plus")).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
				}).
				OnClick(r.do(func() { r.openThemeEditor("") }))
		})
	})
}

func (r *nativeReader) themeSwatch(def readerThemeDef, custom bool) {
	c := ui.Current()
	sg := r.sig()
	active := func() bool {
		sg.rev.Get()
		return r.themeID == def.id
	}
	label := def.label
	if !custom {
		label = tr(label)
	}
	sw := ui.ButtonBase().Key("reader-sw-"+def.id).
		Style(themeSwatchLook, style.Background(style.RGB(def.bg[0], def.bg[1], def.bg[2])),
			style.When(active, style.BorderWidth(2), style.BorderColor(style.Palette.Accent))).
		Label(label).Tooltip(label)
	sw.Children(func() {
		ui.Text(label).Style(style.FontSize(11), style.SingleLine(true), style.TextColor(style.RGB(def.fg[0], def.fg[1], def.fg[2])))
	})
	if custom {
		id := def.id
		sw.PopoverMenu(func(m *ui.Menu) {
			m.Item(tr("编辑")).OnClick(r.do(func() { r.openThemeEditor(id) }))
			m.Item(tr("删除")).OnClick(r.do(func() { r.deleteCustomTheme(id) }))
		})
	}
	sw.OnClick(r.do(func() { r.chooseTheme(def.id, c.Theme().Dark) }))
}

func (r *nativeReader) themeEditor() {
	st := &r.themes
	editing := bind(r, &st.editing)
	label, bg, fg, invert := bind(r, &st.label), bind(r, &st.bg), bind(r, &st.fg), bind(r, &st.invert)
	darkTheme := func() bool {
		return luma(themeRGBOf(bg.Get())) < luma(themeRGBOf(fg.Get()))
	}
	marginModal(editing, func() {
		ui.Watch(darkTheme, func(dark, _ bool) {
			if !dark && st.invert {
				st.invert = false
				r.changed()
			}
		})
		ui.Column().Style(style.Width(320), style.Gap(spacePair)).Children(func() {
			ui.Row().Style(style.Gap(spaceGroup), style.Align(style.Center)).Children(func() {
				ui.Text(tr("主题名称："))
				thIn := ui.TextInput(label).Style(style.Grow(1)).AutoFocus().Label(tr("主题名称"))
				if r.opts.App != nil {
					r.opts.App.trackReaderTextInput(thIn)
				}
			})
			ui.Row().Style(style.Gap(spaceGroup), style.Align(style.Center)).Children(func() {
				ui.Text(tr("背景色"))
				ui.ColorWell(bg).Label(tr("背景色"))
			})
			ui.Row().Style(style.Gap(spaceGroup), style.Align(style.Center)).Children(func() {
				ui.Text(tr("前景色："))
				ui.ColorWell(fg).Label(tr("前景色"))
			})
			ui.Checkbox(invert, tr("图片反色")).Disabled(func() bool { return !darkTheme() })
			ui.Row().Style(style.Gap(spaceGroup), style.Justify(style.End)).Children(func() {
				ui.Button(tr("取消")).OnClick(r.do(func() { st.editing = false }))
				ui.PrimaryButton(tr("保存")).Disabled(func() bool { return strings.TrimSpace(label.Get()) == "" }).OnClick(r.do(func() {
					st.label, st.bg, st.fg, st.invert = label.Peek(), bg.Peek(), fg.Peek(), invert.Peek()
					r.saveThemeEditor()
				}))
			})
		})
	})
}
