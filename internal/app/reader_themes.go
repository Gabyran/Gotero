//go:build mygo_v0_pending

package app

import (
	"strconv"
	"strings"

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
	bg      ui.Color
	fg      ui.Color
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

func themeRGBOf(c ui.Color) [3]uint8 {
	return [3]uint8{c.R, c.G, c.B}
}

func themeUIColor(s string, fallback ui.Color) ui.Color {
	c, ok := themeRGB(s)
	if !ok {
		return fallback
	}
	return ui.RGB(c[0], c[1], c[2])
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
		s.bg = themeUIColor(t.Background, ui.RGB(255, 255, 255))
		s.fg = themeUIColor(t.Foreground, ui.RGB(0, 0, 0))
		s.invert = t.InvertImages
	} else {
		s.label = ""
		s.bg, s.fg, s.invert = ui.RGB(255, 255, 255), ui.RGB(0, 0, 0), false
		if def, ok := r.themeDef(r.themeID); ok && r.themeID != "" {
			s.bg = ui.RGB(def.bg[0], def.bg[1], def.bg[2])
			s.fg = ui.RGB(def.fg[0], def.fg[1], def.fg[2])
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

func (r *nativeReader) themeOverlays(c *ui.Context, anchor ui.Element) {
	marginPopover(c, anchor, &r.themes.open, func() { r.themePanel(c) })
	r.themeEditor(c)
	r.paperColorDialog(c)
}

func (r *nativeReader) themeMenu(c *ui.Context) {
	t := c.Theme()
	btn := ui.Button(c.Key("reader-theme"), "").Label(tr("主题")).Tooltip(tr("主题")).Padding(2, 4).Radius(4)
	hovered := btn.Hovered()
	if hovered {
		btn.Background(t.SurfaceHover)
	}
	hoverFade(btn, hovered)
	btn.Children(func() {
		ui.Icon(c, icons.Get("palette")).FontSize(14).TextColor(t.TextMuted)
	})
	if btn.Clicked() {
		r.themes.open = !r.themes.open
		if r.themes.open {
			r.loadCustomThemes()
			r.syncPageTheme(t.Dark)
		}
	}
	r.themeOverlays(c, btn)
}

func (r *nativeReader) themePanel(c *ui.Context) {
	dark := c.Theme().Dark
	ui.Column(c).Width(260).Gap(8).Children(func() {
		r.paperRow(c, dark)
		ui.Divider(c)
		ui.Text(c, "更多主题").FontSize(11).TextColor(c.Theme().TextMuted)
		ui.Row(c).Width(260).Wrap().Gap(6).Children(func() {
			for _, def := range readerThemeDefs {
				r.themeSwatch(c, def, false, dark)
			}
			for _, ct := range r.themes.list {
				r.themeSwatch(c, customThemeDef(ct), true, dark)
			}
			add := ui.Button(c.Key("reader-theme-add"), "").Label("新增主题").Tooltip("新增主题").
				Size(70, 32).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
			hovered := add.Hovered()
			if hovered {
				add.Background(c.Theme().SurfaceHover)
			}
			hoverFade(add, hovered)
			add.Children(func() {
				ui.Icon(c, icons.Get("plus")).FontSize(14).TextColor(c.Theme().TextMuted)
			})
			if add.Clicked() {
				r.openThemeEditor("")
			}
		})
	})
}

func (r *nativeReader) themeSwatch(c *ui.Context, def readerThemeDef, custom, dark bool) {
	active := r.themeID == def.id
	sw := ui.ButtonBase(c).Key("reader-sw-"+def.id).Size(70, 32).Radius(6).Focusable().
		AlignItems(ui.Center).Justify(ui.Center).Label(def.label).Tooltip(def.label).
		Background(ui.RGB(def.bg[0], def.bg[1], def.bg[2]))
	if active {
		sw.Border(2, c.Theme().Accent)
	} else {
		sw.Border(1, c.Theme().Border)
	}
	sw.Children(func() {
		ui.Text(c, def.label).FontSize(11).SingleLine().TextColor(ui.RGB(def.fg[0], def.fg[1], def.fg[2]))
	})
	if custom {
		id := def.id
		sw.PopoverMenu(func(m *ui.Menu) {
			if m.Item("编辑").Chosen() {
				r.openThemeEditor(id)
			}
			if m.Item("删除").Chosen() {
				r.deleteCustomTheme(id)
			}
		})
	}
	if sw.Clicked() {
		r.chooseTheme(def.id, dark)
	}
}

func (r *nativeReader) themeEditor(c *ui.Context) {
	s := &r.themes
	if !s.editing {
		return
	}
	darkTheme := luma(themeRGBOf(s.bg)) < luma(themeRGBOf(s.fg))
	if !darkTheme {
		s.invert = false
	}
	marginModal(c, &s.editing, func() {
		ui.Column(c).Width(320).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "主题名称：")
				ui.TextInput(c, &s.label).Grow(1).AutoFocus().Label("主题名称")
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "背景色")
				ui.ColorWell(c, &s.bg).Label("背景色")
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "前景色：")
				ui.ColorWell(c, &s.fg).Label("前景色")
			})
			ui.Checkbox(c, &s.invert, "图片反色").Disabled(!darkTheme)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					s.editing = false
				}
				if ui.PrimaryButton(c, "保存").Disabled(strings.TrimSpace(s.label) == "").Clicked() {
					r.saveThemeEditor()
				}
			})
		})
	})
}
