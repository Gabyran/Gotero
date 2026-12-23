package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	settingsTitleFont = "Songti SC, STSong, SimSun, Noto Serif CJK SC, serif"
	settingsRowLabel  = 13
	settingsRowDesc   = 12
)

var (
	settingsRowStyle  = s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(spacePair), s.Padding(spaceGroup, spaceInset), s.MinHeight(40))
	settingsDescStyle = s.Of(s.FontSize(settingsRowDesc), s.LineHeight(1.42), s.TextColor(s.Palette.TextMuted))
)

func marginColor(t *ui.Theme) s.Color {
	return margin(t).Margin
}

func settingsRuleColor(t *ui.Theme) s.Color {
	return colorMix(t.Resolve(t.Border), t.Resolve(t.Surface), 0.3)
}

func (a *App) settingsHead(title, desc string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight), s.Padding(0, 0, spaceGroup, 0)).Children(func() {
		ui.Text(title).Style(s.Font(settingsTitleFont), s.FontSize(20), s.FontWeight(600), s.LineHeight(1.3))
		if desc != "" {
			ui.Text(desc).Style(settingsDescStyle)
		}
	})
}

func (a *App) settingsCap(title string, extra func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceInset, 0, 0, 0)).Children(func() {
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(600), s.LineHeight(1.33), s.TextColor(s.Palette.TextMuted))
		if extra != nil {
			ui.Spacer()
			extra()
		}
	})
}

func (a *App) settingsCard(rows func()) {
	ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10)).Children(rows)
}

func (a *App) settingsRowSep() {
	c := ui.Current()
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(0, 0),
		s.Background(func() s.Color { return settingsRuleColor(c.Theme()) }))
}

func (a *App) settingsRowText(label, desc string) ui.Element {
	return ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
		if label != "" {
			ui.Text(label).Style(s.FontSize(settingsRowLabel), s.LineHeight(1.23))
		}
		if desc != "" {
			ui.Text(desc).Style(settingsDescStyle)
		}
	})
}

func (a *App) settingsRow(label, desc string, control func()) {
	ui.Row().Style(settingsRowStyle).Children(func() {
		a.settingsRowText(label, desc)
		if control != nil {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(control)
		}
	})
}

func (a *App) settingsSwitchRow(label, desc string, v *ui.Signal[bool], onChange func(on bool)) ui.Element {
	changed := func() {
		if onChange != nil {
			onChange(v.Peek())
		}
	}
	return ui.Row().Style(settingsRowStyle).Children(func() {
		a.settingsRowText(label, desc).Style(s.Cursor(s.CursorPointer)).OnClick(func() {
			v.Set(!v.Peek())
			changed()
		})
		ui.Switch(v, "").Label(label).OnChange(changed)
	})
}

func (a *App) settingsStackRow(label, desc string, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset)).Children(func() {
		if label != "" || desc != "" {
			a.settingsRowText(label, desc)
		}
		if body != nil {
			body()
		}
	})
}
