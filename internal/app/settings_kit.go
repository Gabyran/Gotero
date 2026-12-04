package app

import "github.com/egoist/mygo/ui"

const (
	settingsTitleFont = "Songti SC, STSong, SimSun, Noto Serif CJK SC, serif"
	settingsRowLabel  = 13
	settingsRowDesc   = 12
)

func marginColor(t *ui.Theme) ui.Color {
	if t != nil && t.Dark {
		return ui.Hex("#1c1e23")
	}
	return ui.Hex("#f3f2ee")
}

func settingsRuleColor(t *ui.Theme) ui.Color {
	return colorMix(t.Border, t.Surface, 0.3)
}

func (a *App) settingsHead(c *ui.Context, title, desc string) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(4).Padding(0, 0, 4, 0).Children(func() {
		ui.Text(c, title).Font(settingsTitleFont).FontSize(20).FontWeight(600).LineHeight(1.3)
		if desc != "" {
			ui.Text(c, desc).FontSize(settingsRowDesc).LineHeight(1.42).TextColor(t.TextMuted)
		}
	})
}

func (a *App) settingsCap(c *ui.Context, title string, extra func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(14, 2, 0, 2).Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(600).LineHeight(1.33).TextColor(t.TextMuted)
		if extra != nil {
			ui.Spacer(c)
			extra()
		}
	})
}

func (a *App) settingsCard(c *ui.Context, rows func()) {
	t := c.Theme()
	ui.Column(c).FillWidth().Background(t.Surface).Border(1, t.Border).Radius(10).Children(rows)
}

func (a *App) settingsRowSep(c *ui.Context) {
	ui.Box(c).FillWidth().Height(1).Margin(0, 1).Background(settingsRuleColor(c.Theme()))
}

func (a *App) settingsRowText(c *ui.Context, label, desc string) ui.Element {
	t := c.Theme()
	return ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
		if label != "" {
			ui.Text(c, label).FontSize(settingsRowLabel).LineHeight(1.23)
		}
		if desc != "" {
			ui.Text(c, desc).FontSize(settingsRowDesc).LineHeight(1.42).TextColor(t.TextMuted)
		}
	})
}

func (a *App) settingsRow(c *ui.Context, label, desc string, control func()) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(40).Children(func() {
		a.settingsRowText(c, label, desc).IgnoreInput(true)
		if control != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(control)
		}
	})
}

func (a *App) settingsSwitchRow(c *ui.Context, key, label, desc string, v *bool) bool {
	changed := false
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(40).Children(func() {
		if a.settingsRowText(c, label, desc).Cursor(ui.CursorPointer).Clicked() {
			*v = !*v
			changed = true
		}
		ctx := c
		if key != "" {
			ctx = c.Key(key)
		}
		if ui.Switch(ctx, v).Label(label).Changed() {
			changed = true
		}
	})
	return changed
}

func (a *App) settingsStackRow(c *ui.Context, label, desc string, body func()) {
	ui.Column(c).FillWidth().Gap(6).Padding(9, 14).Children(func() {
		if label != "" || desc != "" {
			a.settingsRowText(c, label, desc).IgnoreInput(true)
		}
		if body != nil {
			body()
		}
	})
}
