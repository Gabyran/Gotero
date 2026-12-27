package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/reader"
)

const (
	prefAnnotColors  = "reader.annotationColors"
	prefAnnotPen     = "reader.annotationPenColor"
	annotColorOther  = "other"
	annotToolbarMax  = 6
	annotToolbarShow = 5
)

func annotColorsFromPref(pref func(key, def string) string) []reader.AnnotColor {
	if pref == nil {
		return reader.DefaultAnnotColorsCopy()
	}
	list, err := reader.ParseAnnotColors(pref(prefAnnotColors, ""))
	if err != nil || len(list) == 0 {
		return reader.DefaultAnnotColorsCopy()
	}
	return list
}

func (a *App) annotColors() []reader.AnnotColor { return annotColorsFromPref(a.st.Pref) }

func annotPenDefault(pref func(key, def string) string) string {
	list := annotColorsFromPref(pref)
	if pref != nil {
		if hex, ok := reader.ParseAnnotColorHex(pref(prefAnnotPen, "")); ok {
			return hex
		}
	}
	if len(list) > 0 {
		return list[0].Value
	}
	return reader.DefaultAnnotColors[0].Value
}

func annotPenSave(set func(key, value string) error, hex string) {
	if set == nil {
		return
	}
	if norm, ok := reader.ParseAnnotColorHex(hex); ok {
		_ = set(prefAnnotPen, norm)
	}
}

func (a *App) saveAnnotColors(list []reader.AnnotColor) error {
	raw, err := reader.EncodeAnnotColors(list)
	if err != nil {
		return err
	}
	if err := a.st.SetPref(prefAnnotColors, raw); err != nil {
		return err
	}
	a.reloadAnnotColors()
	return nil
}

func (a *App) resetAnnotColors() error {
	if err := a.st.SetPref(prefAnnotColors, ""); err != nil {
		return err
	}
	a.reloadAnnotColors()
	return nil
}

func (a *App) reloadAnnotColors() {
	for _, tab := range a.allTabs() {
		if tab == nil {
			continue
		}
		if tab.r != nil {
			tab.r.loadAnnotations()
		}
		if tab.flow != nil {
			tab.flow.loadAnnotations()
		}
	}
	a.prefsChanged()
}

func (r *nativeReader) annotColors() []reader.AnnotColor { return annotColorsFromPref(r.opts.Pref) }

func (r *flowReader) annotColors() []reader.AnnotColor { return annotColorsFromPref(r.opts.Pref) }

func (a *App) annotColorNames() map[string]string {
	names := make(map[string]string)
	for _, c := range a.annotColors() {
		if reader.DefaultAnnotColorName(c.Value) == c.Name {
			continue
		}
		names[c.Value] = c.Name
	}
	return names
}

func annotColorLabel(list []reader.AnnotColor, hex string) string {
	if name := reader.AnnotColorNameIn(list, hex); name != "" {
		return name
	}
	if name := reader.DefaultAnnotColorName(hex); name != "" {
		return name
	}
	return "调色板外的颜色"
}

func annotColorHexOf(list []reader.AnnotColor, hex string) string {
	if norm, ok := reader.ParseAnnotColorHex(hex); ok {
		return norm
	}
	if len(list) > 0 {
		return list[0].Value
	}
	return reader.DefaultAnnotColors[0].Value
}

func annotColorInPalette(list []reader.AnnotColor, hex string) bool {
	norm, ok := reader.ParseAnnotColorHex(hex)
	if !ok {
		return false
	}
	for _, c := range list {
		if c.Value == norm {
			return true
		}
	}
	return false
}

func annotColorSwatch(list []reader.AnnotColor, hex string) string {
	switch strings.ToLower(annotColorHexOf(list, hex)) {
	case "#ffd400":
		return "🟨"
	case "#ff6666":
		return "🟥"
	case "#5fb236":
		return "🟩"
	case "#2ea8e5":
		return "🟦"
	case "#a28ae5":
		return "🟪"
	case "#e56eee":
		return "🌸"
	case "#f19837":
		return "🟧"
	case "#aaaaaa":
		return "⬜"
	}
	return "🎨"
}

func annotColorShown(name string) string {
	for _, d := range reader.DefaultAnnotColors {
		if d.Name == name {
			return tr(name)
		}
	}
	return name
}

func annotColorStored(shown string) string {
	for _, d := range reader.DefaultAnnotColors {
		if shown == d.Name || shown == tr(d.Name) {
			return d.Name
		}
	}
	return shown
}

func annotColorMenuLabel(list []reader.AnnotColor, value, name string) string {
	name = annotColorShown(name)
	label := annotColorSwatch(list, value) + " " + name
	if !annotColorInPalette(list, value) {
		label += " " + value
	}
	return label
}

func annotColorsFold(list []reader.AnnotColor) (head []reader.AnnotColor, rest []reader.AnnotColor) {
	if len(list) <= annotToolbarMax {
		return list, nil
	}
	return list[:annotToolbarShow], list[annotToolbarShow:]
}

func (r *nativeReader) pickPen(hex string) {
	r.pen = hex
	annotPenSave(r.opts.PrefSet, hex)
}

func (r *flowReader) pickPen(hex string) {
	r.pen = hex
	annotPenSave(r.opts.PrefSet, hex)
}

func annotColorMenuItem(m *ui.Menu, list []reader.AnnotColor, value, name string) *ui.MenuItem {
	it := m.Item(annotColorMenuLabel(list, value, name))
	name = annotColorShown(name)
	it.Content(func(content ui.MenuItemContent) {
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(10), s.Height(10), s.Radius(5), s.Background(s.Hex(annotColorHexOf(list, value)))).
				Label("颜色圆点 " + name)
			ui.Text(name)
			if !annotColorInPalette(list, value) {
				ui.Text(value).Style(s.TextColor(func() s.Color {
					if content.Highlighted.Get() {
						return s.Palette.AccentText
					}
					return s.Palette.TextMuted
				}))
			}
		})
	})
	return it
}
