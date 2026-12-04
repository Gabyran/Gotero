package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

func (a *App) updateToast(c *ui.Context) {
	u := a.updater()
	snap := u.snapshot()
	if snap.Status != updateAvailable || u.toastIsDismissed() {
		return
	}
	t := c.Theme()
	m := margin(t)
	shadowCol := ui.RGBA(17, 19, 24, 0.14)
	if t.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.45)
	}

	ver := formatUpdateVersion(snap.AvailableVersion)
	title := tr("发现新版本")
	if ver != "" {
		title = trf("发现新版本 %s", ver)
	}
	summary := updateToastSummary(snap.ReleaseNotes)

	ui.Column(c.Key("update-toast")).Absolute().Right(16).Bottom(38).Width(328).
		Background(m.Card).Border(1, m.SeparatorStrong).Radius(12).Padding(14, 16).Gap(10).
		Shadow(0, 8, 24, 0, shadowCol).Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
			ui.Row(c).Size(30, 30).Radius(8).Center().Background(m.AccentSoft).Shrink(0).Children(func() {
				ui.Icon(c, icons.Get("download")).FontSize(15).TextColor(t.Accent)
			})
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(t.Text)
				ui.Text(c, summary).FontSize(12).LineHeight(1.4).TextColor(t.TextMuted).MaxLines(2)
			})
		})
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
			if ui.Button(c.Key("update-toast-later"), tr("稍后")).Clicked() {
				u.dismissToast()
			}
			if ui.PrimaryButton(c.Key("update-toast-open"), tr("查看并更新")).Clicked() {
				u.dismissToast()
				u.openAbout()
			}
		})
	})
}

func updateToastSummary(notes string) string {
	for _, raw := range strings.Split(notes, "\n") {
		line := strings.TrimSpace(raw)
		line = strings.TrimLeft(line, "•-*# \t")
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return tr("新版本已就绪，点击查看更新说明并安装。")
}
