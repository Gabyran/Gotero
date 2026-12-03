package app

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const appVersionFallback = "0.1.0"

const appLicenseLine = "gotero 是自由软件，依照 GNU Affero 通用公共许可证第 3 版（AGPL-3.0）发布。"

func appVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return appVersionFallback
}

func (a *App) openAbout() {
	if a.aboutWin != nil {
		a.aboutWin.Show()
		a.aboutWin.Focus()
		a.aboutWin.Update(func() {})
		return
	}
	a.aboutWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("关于 gotero"),
		Width:     480,
		Height:    410,
		MinWidth:  400,
		MinHeight: 340,
		StateKey:  "about",
		Content:   ui.View(a.aboutView),
	})
	a.aboutWin.OnClosed(func() { a.aboutWin = nil })
	a.aboutWin.Show()
	a.aboutWin.Focus()
}

func (a *App) aboutView(c *ui.Context) {
	t := c.Theme()
	u := a.updater()
	snap := u.snapshot()

	ui.Column(c).Fill().Padding(22, 24).Gap(10).Children(func() {
		ui.Text(c, "gotero").FontSize(24).Bold()
		ui.Text(c, trf("版本 %s", appVersion())).FontSize(12.5).TextColor(t.TextMuted)
		if a.st != nil {
			if s := a.statsLine(); s != "" {
				ui.Text(c, s).FontSize(11.5).TextColor(t.TextMuted)
			}
		}

		ui.Divider(c)

		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, tr("软件更新")).FontSize(13).Bold()
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				statusColor := t.Text
				switch snap.Status {
				case updateError:
					statusColor = t.Danger
				case updateUnconfigured:
					statusColor = t.TextMuted
				case updateAvailable, updateReadyToRelaunch:
					statusColor = t.Accent
				}
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, updateStatusText(snap)).FontSize(12.5).TextColor(statusColor)
					if snap.LastCheckedAt != "" {
						ui.Text(c, formatLastCheckedText(snap.LastCheckedAt)).FontSize(11).TextColor(t.TextMuted)
					}
				})

				switch snap.Status {
				case updateAvailable:
					if ui.Button(c.Key("about-update-install"), tr("下载并安装")).Clicked() {
						u.InstallAsync()
					}
				case updateDownloading:
					ui.Button(c.Key("about-update-downloading"), tr("正在下载…")).Disabled(true)
				case updateReadyToRelaunch:
					if ui.Button(c.Key("about-update-relaunch"), tr("立即重启以应用更新")).Clicked() {
						u.Relaunch()
					}
				case updateChecking:
					ui.Button(c.Key("about-update-check"), tr("检查更新…")).Disabled(true)
				default:
					if ui.Button(c.Key("about-update-check"), tr("检查更新…")).Clicked() {
						u.CheckAsync()
					}
				}
			})

			if snap.Status == updateAvailable {
				if notes := strings.TrimSpace(snap.ReleaseNotes); notes != "" {
					ui.Box(c).Padding(8, 10).Radius(6).Background(t.Surface).Children(func() {
						ui.Text(c, notes).FontSize(11.5).TextColor(t.TextMuted)
					})
				}
			}

			ui.Column(c).Gap(6).Children(func() {
				autoCheck := snap.AutoCheck
				if ui.Checkbox(c.Key("about-update-autocheck"), &autoCheck, tr("自动检查更新")).FontSize(12).Changed() {
					_ = u.SetAutoCheck(autoCheck)
				}
				prereleases := snap.Prereleases
				if ui.Checkbox(c.Key("about-update-prereleases"), &prereleases, tr("接收测试版（Beta）")).FontSize(12).Changed() {
					_ = u.SetPrereleases(prereleases)
				}
			})
		})

		ui.Divider(c)
		ui.Text(c, tr(appLicenseLine)).FontSize(11.5).Selectable()
	})
}
