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

func isDevAppVersion(v string) bool {
	s := strings.ToLower(strings.TrimSpace(v))
	return strings.Contains(s, "dev") || strings.Contains(s, "local")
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
		Height:    450,
		MinWidth:  400,
		MinHeight: 380,
		StateKey:  "about",
		Content:   ui.View(a.aboutView),
	})
	a.aboutWin.OnClosed(func() { a.aboutWin = nil })
	a.aboutWin.Show()
	a.aboutWin.Focus()
}

func (a *App) aboutView(c *ui.Context) {
	th := a.styledTheme(c.Theme())
	c.SetTheme(th)
	t := th
	m := margin(t)
	u := a.updater()
	snap := u.snapshot()
	ver := appVersion()
	isDev := !snap.Enabled || isDevAppVersion(ver)

	ui.Column(c).Fill().Background(t.Background).Padding(22, 24).Gap(12).Children(func() {
		ui.Column(c).Gap(6).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "gotero").Font(settingsTitleFont).FontSize(24).FontWeight(600).LineHeight(1.2).TextColor(t.Text)
				ui.Box(c).Padding(2, 8).Radius(999).Background(m.Fill).Border(1, m.Separator).Children(func() {
					ui.Text(c, trf("版本 %s", ver)).FontSize(11.5).TextColor(m.InkSecondary).SingleLine()
				})
				if isDev {
					ui.Box(c).Padding(2, 8).Radius(999).Background(m.Warn.Alpha(0.14)).Border(1, m.Warn.Alpha(0.32)).Children(func() {
						ui.Text(c, tr("开发版")).FontSize(11).FontWeight(600).TextColor(m.Warn).SingleLine()
					})
				}
				ui.Spacer(c)
				if ghostUpdateAction(c, "about-changelog", tr("更新日志")).Clicked() {
					a.openWhatsNewManual()
				}
			})
			if a.st != nil {
				if s := a.statsLine(); s != "" {
					ui.Text(c, s).FontSize(12).TextColor(t.TextMuted)
				}
			}
		})

		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, tr("软件更新")).FontSize(12).FontWeight(600).TextColor(t.TextMuted).Padding(2, 2, 0, 2)
			a.settingsCard(c, func() {
				ui.Column(c).FillWidth().Children(func() {
					ui.Row(c).FillWidth().Padding(12, 14).Gap(10).AlignItems(ui.Center).Children(func() {
						dotColor := m.Idle
						statusColor := t.Text
						switch snap.Status {
						case updateError:
							dotColor = t.Danger
							statusColor = t.Danger
						case updateUnconfigured:
							dotColor = m.Idle
							statusColor = t.TextMuted
						case updateUpToDate:
							dotColor = m.OK
						case updateAvailable, updateChecking, updateDownloading:
							dotColor = t.Accent
							statusColor = t.Accent
						case updateReadyToRelaunch:
							dotColor = m.OK
							statusColor = t.Accent
						}

						ui.Box(c).Size(8, 8).Radius(4).Background(dotColor).Shrink(0)
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, updateStatusText(snap)).FontSize(13).FontWeight(500).TextColor(statusColor)
							if sub := aboutUpdateSubtitle(snap); sub != "" {
								ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted)
							}
						})

						switch snap.Status {
						case updateAvailable:
							if ui.PrimaryButton(c.Key("about-update-install"), tr("下载并安装")).Clicked() {
								u.InstallAsync()
							}
						case updateDownloading:
							ui.Button(c.Key("about-update-downloading"), tr("正在下载…")).Disabled(true)
						case updateReadyToRelaunch:
							if ui.PrimaryButton(c.Key("about-update-relaunch"), tr("立即重启以应用更新")).Clicked() {
								u.Relaunch()
							}
						case updateChecking:
							ui.Button(c.Key("about-update-check"), tr("检查更新…")).Disabled(true)
						case updateError:
							if ui.Button(c.Key("about-update-retry"), tr("重试")).Clicked() {
								u.CheckAsync()
							}
						case updateUnconfigured:
							ui.Button(c.Key("about-update-check"), tr("检查更新…")).Disabled(true)
						default:
							if ui.Button(c.Key("about-update-check"), tr("检查更新…")).Clicked() {
								u.CheckAsync()
							}
						}
					})

					if snap.Status == updateDownloading {
						ui.Box(c).FillWidth().Padding(0, 14, 12, 14).Children(func() {
							updateProgressBox(c, snap)
						})
					}

					if snap.Status == updateAvailable || snap.Status == updateReadyToRelaunch {
						if notes := strings.TrimSpace(snap.ReleaseNotes); notes != "" {
							_, winH := c.Size()
							notesMaxH := max(float32(80), min(float32(140), winH-360))
							ui.Box(c).FillWidth().Padding(0, 14, 12, 14).Children(func() {
								renderUpdateChangelog(c, "about-update-cl", notes, notesMaxH)
							})
						}
					}

					a.settingsRowSep(c)

					autoCheck := snap.AutoCheck
					if a.settingsSwitchRow(c, "about-update-autocheck", tr("自动检查更新"), "", &autoCheck) {
						_ = u.SetAutoCheck(autoCheck)
					}

					a.settingsRowSep(c)

					autoDownload := snap.AutoDownload
					if a.settingsSwitchRow(c, "about-update-autodownload", tr("自动下载更新"), "", &autoDownload) {
						_ = u.SetAutoDownload(autoDownload)
					}

					a.settingsRowSep(c)

					prereleases := snap.Prereleases
					if a.settingsSwitchRow(c, "about-update-prereleases", tr("接收测试版（Beta）"), "", &prereleases) {
						_ = u.SetPrereleases(prereleases)
					}
				})
			})
		})

		ui.Spacer(c)
		ui.Text(c, tr(appLicenseLine)).FontSize(11.5).LineHeight(1.4).TextColor(t.TextMuted).Selectable()
	})
}

func aboutUpdateSubtitle(snap updateSnapshot) string {
	switch snap.Status {
	case updateUnconfigured:
		return tr("开发或本地构建未配置签名更新源。")
	case updateError:
		if snap.LastCheckedAt != "" {
			return formatLastCheckedText(snap.LastCheckedAt)
		}
		return tr("请检查网络连接或稍后重试。")
	default:
		if snap.LastCheckedAt != "" {
			return formatLastCheckedText(snap.LastCheckedAt)
		}
		if snap.Status == updateIdle {
			return tr("点击右侧按钮检查是否有可用更新")
		}
		return ""
	}
}
