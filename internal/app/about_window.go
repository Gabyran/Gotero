package app

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const appVersionFallback = "0.1.0"

const appLicenseLine = "Gotero 是自由软件，依照 GNU Affero 通用公共许可证第 3 版（AGPL-3.0）发布。"

var (
	aboutVersionBadge = s.Of(
		s.Padding(spaceHair, spaceGroup), s.Radius(999),
		s.Background(marginStyle.Fill),
		s.BorderWidth(1), s.BorderColor(marginStyle.Separator),
	)
	aboutDevBadge = s.Of(
		s.Padding(spaceHair, spaceGroup), s.Radius(999),
		s.Background(marginStyle.Warn.Alpha(0.14)),
		s.BorderWidth(1), s.BorderColor(marginStyle.Warn.Alpha(0.32)),
	)
)

func appVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return appVersionFallback
}

func isDevAppVersion(v string) bool {
	str := strings.ToLower(strings.TrimSpace(v))
	return strings.Contains(str, "dev") || strings.Contains(str, "local")
}

func (a *App) openAbout() {
	if a.aboutWin != nil {
		a.aboutWin.Show()
		a.aboutWin.Focus()
		a.notifyAboutUpdate()
		return
	}
	a.aboutWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("关于 Gotero"),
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

func (a *App) aboutView() {
	a.useTheme()
	a.langScope(func() {
		c := ui.Current()
		size := c.Size()
		u := a.updater()
		snap := ui.NewMemoFunc(a.updateSnap, nil)
		ver := appVersion()

		initSnap := u.snapshot()
		autoCheck := ui.NewSignal(initSnap.AutoCheck)
		autoDownload := ui.NewSignal(initSnap.AutoDownload)
		prereleases := ui.NewSignal(initSnap.Prereleases)
		ui.Watch(a.sig().updateRev.Get, func(int, int) {
			sn := u.snapshot()
			autoCheck.Set(sn.AutoCheck)
			autoDownload.Set(sn.AutoDownload)
			prereleases.Set(sn.Prereleases)
		})

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Padding(spaceSection, spaceSection), s.Gap(spacePair)).Children(func() {
			ui.Column().Style(s.Gap(spaceGroup)).Children(func() {
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Text("Gotero").Style(s.Font(settingsTitleFont), s.FontSize(24), s.FontWeight(600), s.LineHeight(1.2), s.TextColor(s.Palette.Text))
					ui.Box().Style(aboutVersionBadge).Children(func() {
						ui.Text(trf("版本 %s", ver)).Style(s.FontSize(11.5), s.TextColor(marginStyle.InkSecondary), s.SingleLine(true))
					})
					ui.Show(func() bool { return !snap.Get().Enabled || isDevAppVersion(ver) }, func() {
						ui.Box().Style(aboutDevBadge).Children(func() {
							ui.Text(tr("开发版")).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(marginStyle.Warn), s.SingleLine(true))
						})
					})
					ui.Spacer()
					ghostUpdateAction(tr("更新日志")).OnClick(a.openWhatsNewManual)
				})
				if a.st != nil {
					if st := a.statsLine(); st != "" {
						ui.Text(st).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					}
				}
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
				ui.Text(tr("软件更新")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Padding(spaceHair, spaceTight, 0, spaceTight))
				a.settingsCard(func() {
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
							ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true),
								s.Background(func() s.Color { return aboutDotColor(snap.Get().Status) }))
							ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
								ui.Text(func() string { return updateStatusText(snap.Get()) }).
									Style(s.FontSize(13), s.FontWeight(500),
										s.TextColor(func() s.Color { return aboutStatusColor(snap.Get().Status) }))
								ui.Show(func() bool { return aboutUpdateSubtitle(snap.Get()) != "" }, func() {
									ui.Text(func() string { return aboutUpdateSubtitle(snap.Get()) }).
										Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
								})
							})

							ui.DynamicOn(func() updateStatus { return snap.Get().Status }, func(st updateStatus) {
								switch st {
								case updateAvailable:
									ui.PrimaryButton(tr("下载并安装")).Key("about-update-install").OnClick(func() {
										u.InstallAsync()
									})
								case updateDownloading:
									ui.Button(tr("正在下载…")).Key("about-update-downloading").Disabled(true)
								case updateReadyToRelaunch:
									ui.PrimaryButton(tr("立即重启以应用更新")).Key("about-update-relaunch").OnClick(func() {
										u.Relaunch()
									})
								case updateChecking:
									ui.Button(tr("检查更新…")).Key("about-update-check").Disabled(true)
								case updateError:
									ui.Button(tr("重试")).Key("about-update-retry").OnClick(func() {
										u.CheckAsync()
									})
								case updateUnconfigured:
									ui.Button(tr("检查更新…")).Key("about-update-check").Disabled(true)
								default:
									ui.Button(tr("检查更新…")).Key("about-update-check").OnClick(func() {
										u.CheckAsync()
									})
								}
							})
						})

						ui.Show(func() bool { return snap.Get().Status == updateDownloading }, func() {
							ui.Box().Style(s.Width(s.Fill), s.Padding(0, spaceInset, spacePair, spaceInset)).Children(func() {
								updateProgressBox(snap.Get)
							})
						})

						ui.Show(func() bool {
							sn := snap.Get()
							return (sn.Status == updateAvailable || sn.Status == updateReadyToRelaunch) &&
								strings.TrimSpace(sn.ReleaseNotes) != ""
						}, func() {
							ui.Box().Style(s.Width(s.Fill), s.Padding(0, spaceInset, spacePair, spaceInset)).Children(func() {
								renderUpdateChangelog(
									func() string { return strings.TrimSpace(snap.Get().ReleaseNotes) },
									func() float32 { return max(float32(80), min(float32(140), size.Get().Height-360)) },
								)
							})
						})

						a.settingsRowSep()
						a.settingsSwitchRow(tr("自动检查更新"), "", autoCheck, func(on bool) {
							_ = u.SetAutoCheck(on)
						}).Key("about-update-autocheck")

						a.settingsRowSep()
						a.settingsSwitchRow(tr("自动下载更新"), "", autoDownload, func(on bool) {
							_ = u.SetAutoDownload(on)
						}).Key("about-update-autodownload")

						a.settingsRowSep()
						a.settingsSwitchRow(tr("接收测试版（Beta）"), "", prereleases, func(on bool) {
							_ = u.SetPrereleases(on)
						}).Key("about-update-prereleases")
					})
				})
			})

			ui.Spacer()
			ui.Text(tr(appLicenseLine)).Style(s.FontSize(11.5), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted)).Selectable()
		})
	})
}

func aboutDotColor(st updateStatus) s.Color {
	switch st {
	case updateError:
		return s.Palette.Danger
	case updateUnconfigured:
		return marginStyle.Idle
	case updateUpToDate, updateReadyToRelaunch:
		return marginStyle.OK
	case updateAvailable, updateChecking, updateDownloading:
		return s.Palette.Accent
	default:
		return marginStyle.Idle
	}
}

func aboutStatusColor(st updateStatus) s.Color {
	switch st {
	case updateError:
		return s.Palette.Danger
	case updateUnconfigured:
		return s.Palette.TextMuted
	case updateAvailable, updateChecking, updateDownloading, updateReadyToRelaunch:
		return s.Palette.Accent
	default:
		return s.Palette.Text
	}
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
