package app

import "github.com/egoist/mygo/ui"

const (
	settingsTitleFont = "Songti SC"
	settingsRowLabel  = 13
	settingsRowDesc   = 12
)

func marginColor(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(0x1c, 0x1e, 0x23, 1)
	}
	return ui.RGBA(0xf3, 0xf2, 0xee, 1)
}

func settingsRuleColor(t *ui.Theme) ui.Color {
	return colorMix(t.Border, t.Surface, 0.3)
}

func (a *App) settingsHead(c *ui.Context, title, desc string) {
	t := c.Theme()
	ui.Column(c).Gap(4).Padding(0, 0, 4, 0).Children(func() {
		ui.Text(c, title).Font(settingsTitleFont).FontSize(20).FontWeight(600)
		if desc != "" {
			ui.Text(c, desc).FontSize(settingsRowDesc).TextColor(t.TextMuted)
		}
	})
}

func (a *App) settingsCap(c *ui.Context, title string, extra func()) {
	t := c.Theme()
	ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(14, 2, 0, 2).Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(t.TextMuted)
		if extra != nil {
			ui.Spacer(c)
			extra()
		}
	})
}

func (a *App) settingsCard(c *ui.Context, rows func()) {
	t := c.Theme()
	ui.Column(c).Background(t.Surface).BorderWidth(1).BorderColor(t.Border).Radius(10).Children(rows)
}

func (a *App) settingsRowSep(c *ui.Context) {
	ui.Box(c).Height(1).Background(settingsRuleColor(c.Theme()))
}

func (a *App) settingsRowText(c *ui.Context, label, desc string) ui.Element {
	t := c.Theme()
	return ui.Column(c).Gap(2).Grow(1).Children(func() {
		ui.Text(c, label).FontSize(settingsRowLabel)
		if desc != "" {
			ui.Text(c, desc).FontSize(settingsRowDesc).TextColor(t.TextMuted)
		}
	})
}

func (a *App) settingsRow(c *ui.Context, label, desc string, control func()) {
	ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(40).Children(func() {
		a.settingsRowText(c, label, desc)
		if control != nil {
			control()
		}
	})
}

func (a *App) settingsSwitchRow(c *ui.Context, key, label, desc string, v *bool) bool {
	changed := false
	ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(40).Children(func() {
		if a.settingsRowText(c, label, desc).Cursor(ui.CursorPointer).Clicked() {
			*v = !*v
			changed = true
		}
		if ui.Switch(c.Key(key), v).Label(label).Changed() {
			changed = true
		}
	})
	return changed
}

func (a *App) settingsStackRow(c *ui.Context, label, desc string, body func()) {
	ui.Column(c).Gap(8).Padding(10, 14).Children(func() {
		a.settingsRowText(c, label, desc)
		if body != nil {
			body()
		}
	})
}
