package app

import (
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/appicon"
	"gotero/internal/icons"
)

var (
	goteroIconOnce sync.Once
	goteroIconBmp  *ui.Bitmap
)

func goteroAppIconBitmap() *ui.Bitmap {
	goteroIconOnce.Do(func() {
		goteroIconBmp = ui.NewBitmap(appicon.Render(88))
	})
	return goteroIconBmp
}

var updateOnAccent = s.LightDark(s.Hex("#ffffff"), s.Hex("#111318"))

func renderUpdateChangelog(notes func() string, maxH func() float32) {
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(maxH)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Radius(9),
			s.Background(marginStyle.Card), s.BorderWidth(1), s.BorderColor(marginStyle.Separator)).Children(func() {
			ui.DynamicOn(func() string { return strings.TrimSpace(notes()) }, func(src string) {
				if body := parseAIMarkdown(src); src != "" && body != nil {
					md := &aiMarkdown{size: 12.5, line: 19, gap: 7}
					md.render(body)
					return
				}
				ui.Text(tr("此版本未提供更新日志。")).Style(s.FontSize(12), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

type updatePillLook struct {
	icon    string
	label   string
	tooltip string
	tone    s.Color
	onTone  s.Color
	tint    [2]float32
	edge    [2]float32
	static  bool
}

func updatePillLookOf(snap updateSnapshot) updatePillLook {
	ver := formatUpdateVersion(snap.AvailableVersion)
	look := updatePillLook{
		icon:    "arrow-up",
		label:   tr("更新"),
		tooltip: tr("点击查看更新日志"),
		tone:    s.Palette.Accent,
		onTone:  updateOnAccent,
		tint:    [2]float32{0.08, 0.13},
		edge:    [2]float32{0.24, 0.28},
	}
	switch snap.Status {
	case updateAvailable:
		if ver != "" {
			look.tooltip = trf("发现新版本 %s · 点击查看更新日志", ver)
		}
	case updateDownloading:
		look.icon = "download"
		look.static = true
		if snap.TotalBytes > 0 {
			look.label = trf("下载中 %d%%", snap.Progress)
		} else {
			look.label = tr("下载中…")
		}
		if ver != "" {
			look.tooltip = trf("正在下载 %s · 点击查看进度与更新日志", ver)
		}
	case updateReadyToRelaunch:
		look.icon = "rotate-cw"
		look.label = tr("重启更新")
		look.tone, look.onTone = marginStyle.OK, s.Hex("#ffffff")
		look.tint, look.edge = [2]float32{0.12, 0.15}, [2]float32{0.30, 0.34}
		if ver != "" {
			look.tooltip = trf("新版本 %s 已安装 · 点击查看更新日志或立即重启", ver)
		}
	case updateError:
		look.icon = "circle-alert"
		look.label = tr("更新失败")
		look.tone, look.onTone = s.Palette.Danger, s.Hex("#ffffff")
		look.tint, look.edge = [2]float32{0.12, 0.16}, [2]float32{0.30, 0.34}
		if snap.ErrorMessage != "" {
			look.tooltip = tr("更新未能完成：") + snap.ErrorMessage
		}
	}
	return look
}

func (l updatePillLook) style(dark bool) s.Attr {
	i := 0
	if dark {
		i = 1
	}
	base := s.Of(s.Background(l.tone.Alpha(l.tint[i])), s.BorderColor(l.tone.Alpha(l.edge[i])), s.TextColor(l.tone))
	if l.static {
		return base
	}
	return s.Of(base, hoverFade(s.Background(l.tone), s.BorderColor(s.Transparent), s.TextColor(l.onTone)))
}

func (a *App) updatePill() {
	c := ui.Current()
	u := a.updater()
	snap := ui.NewMemo(a.updateSnap)
	look := func() updatePillLook { return updatePillLookOf(snap.Get()) }
	canSnooze := func() bool {
		st := snap.Get().Status
		return st == updateAvailable || st == updateError
	}

	ui.Show(func() bool { return snap.Get().PillVisible }, func() {
		ui.Row().Group().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.ButtonBase().
				Style(s.Height(22), s.Padding(0, spaceGroup, 0, spaceGroup), s.Gap(spaceTight), s.Radius(999), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1),
					s.Dynamic(func() s.Attr { return look().style(c.Theme().Dark) })).
				Label(func() string { return look().label }).
				Tooltip(func() string { return look().tooltip }).
				OnClick(func() {
					a.whatsNew.open = false
					a.syncWhatsNewSignals()
					u.OpenChangelogModal()
				}).
				PopoverMenu(func(menu *ui.Menu) {
					menu.Item(tr("查看更新日志")).OnClick(u.OpenChangelogModal)
					if canSnooze() {
						menu.Item(tr("3 天内不再提示")).OnClick(func() { _ = u.SnoozePill() })
					}
					if snap.Get().Status == updateAvailable {
						menu.Item(tr("跳过此版本")).OnClick(func() { _ = u.SkipAvailableVersion() })
					}
					menu.Separator()
					menu.Item(tr("关于 Gotero…")).OnClick(u.openAbout)
				}).
				Children(func() {
					ui.Icon(func() *ui.SVG { return icons.Get(look().icon) }).Style(s.FontSize(11), s.NoShrink(true))
					ui.Text(func() string { return look().label }).Style(s.FontSize(11.5), s.FontWeight(500), s.SingleLine(true))
				})

			ui.Show(canSnooze, func() {
				ui.ButtonBase().TabStop(false).
					Style(s.Position(s.Absolute), s.Top(-5), s.Right(-5), s.Width(14), s.Height(14), s.Radius(7),
						s.Align(s.Center), s.Justify(s.Center),
						s.Background(marginStyle.Card), s.BorderWidth(1), s.BorderColor(marginStyle.SeparatorStrong),
						s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.14)}),
						s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)),
						s.Opacity(0), s.GroupHover(s.Opacity(1))).
					Label(tr("3 天内不再提示")).Tooltip(tr("3 天内不再提示")).
					OnClick(func() { _ = u.SnoozePill() }).
					Children(func() {
						ui.Icon(icons.Get("x")).Style(s.FontSize(8.5))
					})
			})
		})
	})
}

func (a *App) updateToast() {
	a.updateChangelogModal()
	a.whatsNewModal()
}

func updateModalShows(st updateStatus) bool {
	return st == updateAvailable || st == updateDownloading || st == updateReadyToRelaunch || st == updateError
}

func updateModalTitle(snap updateSnapshot) string {
	ver := formatUpdateVersion(snap.AvailableVersion)
	switch snap.Status {
	case updateAvailable:
		if ver != "" {
			return trf("更新至 %s", ver)
		}
	case updateDownloading:
		if ver != "" {
			return trf("正在下载 %s", ver)
		}
		return tr("正在下载更新…")
	case updateReadyToRelaunch:
		if ver != "" {
			return trf("%s 已就绪", ver)
		}
		return tr("新版本已就绪")
	case updateError:
		return tr("更新未能完成")
	}
	return tr("发现新版本")
}

var (
	updateModalLook = s.Of(
		s.Padding(0), s.Gap(0), s.Radius(12),
		s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(marginStyle.SeparatorStrong),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: s.LightDark(s.RGBA(17, 19, 24, 0.24), s.RGBA(0, 0, 0, 0.55))}),
	)
	updateMetaText  = s.Of(s.FontSize(12), s.SingleLine(true))
	updateBadgeText = s.Of(s.FontSize(10.5), s.SingleLine(true))
	updateFootNote  = s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.MinWidth(0))
)

func (a *App) updateChangelogModal() {
	c := ui.Current()
	u := a.updater()
	snap := ui.NewMemo(a.updateSnap)
	open := ui.NewSignal(false)
	ui.Watch(func() bool {
		sn := snap.Get()
		return sn.ModalOpen && updateModalShows(sn.Status)
	}, func(want, _ bool) {
		open.Set(want)
		if !want {
			u.CloseChangelogModal()
		}
	})
	ui.Watch(open.Get, func(now, was bool) {
		if was && !now {
			u.CloseChangelogModal()
		}
	})
	closeModal := func() { open.Set(false) }
	status := func() updateStatus { return snap.Get().Status }
	title := func() string { return updateModalTitle(snap.Get()) }
	size := c.Size()
	modalH := func() float32 { return min(600, max(320, size.Get().Height-56)) }

	marginDialog(open, motionDimAlpha, func(_, panel ui.Element) {
		panel.Style(updateModalLook,
			s.Width(func() float32 { return min(560, max(360, size.Get().Width-48)) }),
			s.MaxHeight(modalH)).Label(title)

		ui.Column().Style(s.Width(s.Fill)).Children(func() {

			ui.Row().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceEdge, spaceInset, spaceEdge), s.Gap(spacePair), s.Align(s.Start),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
				ui.Image(goteroAppIconBitmap()).Fit(ui.Contain).Style(s.Width(44), s.Height(44), s.Radius(10), s.NoShrink(true)).Label("Gotero")

				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
					ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
						ui.Text(title).Style(s.FontSize(16), s.FontWeight(600), s.LineHeight(1.25), s.SingleLine(true))
						ui.Show(func() bool { return status() == updateReadyToRelaunch }, func() {
							ui.Box().Style(s.Padding(spaceHair, spaceGroup), s.Radius(999), s.Background(marginStyle.OK.Alpha(0.12)),
								s.BorderWidth(1), s.BorderColor(marginStyle.OK.Alpha(0.30))).Children(func() {
								ui.Text(tr("重启后生效")).Style(updateBadgeText, s.FontWeight(500), s.TextColor(marginStyle.OK))
							})
						}, func() {
							ui.Show(func() bool { return isPrereleaseVersion(snap.Get().AvailableVersion) }, func() {
								ui.Box().Style(s.Padding(spaceHair, spaceGroup), s.Radius(999), s.Background(marginStyle.Fill),
									s.BorderWidth(1), s.BorderColor(marginStyle.Separator)).Children(func() {
									ui.Text(tr("测试版")).Style(updateBadgeText, s.TextColor(marginStyle.InkSecondary))
								})
							})
						})
					})

					ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Wrap(true)).Children(func() {
						curVer := formatUpdateVersion(appVersion())
						targetVer := func() string { return formatUpdateVersion(snap.Get().AvailableVersion) }
						dim := s.Of(updateMetaText, s.TextColor(marginStyle.InkTertiary))
						muted := s.Of(updateMetaText, s.TextColor(s.Palette.TextMuted))
						ui.Show(func() bool { return curVer != "" && targetVer() != "" }, func() {
							ui.Text(curVer).Style(dim, s.Strikethrough(true))
							ui.Text("→").Style(dim)
							ui.Text(targetVer).Style(updateMetaText, s.FontWeight(600), s.TextColor(func() s.Color {
								if status() == updateReadyToRelaunch {
									return marginStyle.OK
								}
								return s.Palette.Accent
							}))
						})
						ui.Show(func() bool { return !snap.Get().ReleaseDate.IsZero() }, func() {
							ui.Text("·").Style(dim)
							ui.Text(func() string {
								return trf("%s 发布", snap.Get().ReleaseDate.Local().Format("2006-01-02"))
							}).Style(muted)
						})
						ui.Show(func() bool { return snap.Get().TotalBytes > 0 }, func() {
							ui.Text("·").Style(dim)
							ui.Text(func() string { return formatUpdateBytes(snap.Get().TotalBytes) }).Style(muted)
						})
					})
				})

				ui.ButtonBase().Style(s.Padding(spaceTight), s.Radius(6), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover))).
					Label(tr("关闭")).Tooltip(tr("关闭")).OnClick(closeModal).Children(func() {
					ui.Icon(icons.Get("x")).Style(s.FontSize(14))
				})
			})

			ui.Column().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceEdge, spaceInset, spaceEdge), s.Gap(spacePair)).Children(func() {
				ui.Show(func() bool { return status() == updateDownloading }, func() {
					updateProgressBox(snap.Get)
				})
				ui.Show(func() bool { return status() == updateError }, func() {
					ui.Row().Style(s.Width(s.Fill), s.Padding(spacePair, spacePair), s.Gap(spaceGroup), s.Radius(8), s.Align(s.Center),
						s.TextColor(s.Palette.Danger), s.Background(s.Palette.Danger.Alpha(0.10)),
						s.BorderWidth(1), s.BorderColor(s.Palette.Danger.Alpha(0.32))).Children(func() {
						ui.Icon(icons.Get("circle-alert")).Style(s.FontSize(14), s.NoShrink(true))
						ui.Text(func() string {
							if msg := snap.Get().ErrorMessage; msg != "" {
								return msg
							}
							return tr("更新未能完成，请稍后重试")
						}).Style(s.FontSize(12), s.LineHeight(1.45), s.Grow(1), s.Shrink(1), s.MinWidth(0))
					})
				})
				renderUpdateChangelog(func() string { return snap.Get().ReleaseNotes },
					func() float32 { return max(140, modalH()-260) })
			})

			ui.Row().Style(s.Width(s.Fill), s.Padding(spacePair, spaceEdge, spaceInset, spaceEdge), s.Gap(spaceGroup), s.Align(s.Center),
				s.Background(marginStyle.Margin), s.BorderWidth(1, 0, 0, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
				ui.DynamicOn(status, func(st updateStatus) {
					switch st {
					case updateAvailable:
						ghostUpdateAction(tr("跳过此版本")).OnClick(func() {
							_ = u.SkipAvailableVersion()
							closeModal()
						})
						ghostUpdateAction(tr("3 天后再提醒")).OnClick(func() {
							_ = u.SnoozePill()
							closeModal()
						})
						ui.Spacer()
						ui.Button(tr("稍后")).OnClick(closeModal)
						ui.PrimaryButton(tr("下载并安装")).OnClick(u.InstallAsync)
					case updateDownloading:
						ui.Text(tr("关闭窗口后将在后台继续下载，顶栏可随时查看进度")).Style(updateFootNote)
						ui.Button(tr("后台继续下载")).OnClick(closeModal)
					case updateReadyToRelaunch:
						ui.Text(tr("已打开的标签页与阅读进度将自动恢复")).Style(updateFootNote)
						ui.Button(tr("稍后重启")).OnClick(closeModal)
						ui.PrimaryButton(tr("立即重启以应用更新")).OnClick(func() { u.Relaunch() })
					case updateError:
						ghostUpdateAction(tr("3 天后再提醒")).OnClick(func() {
							_ = u.SnoozePill()
							closeModal()
						})
						ui.Spacer()
						ui.Button(tr("关闭")).OnClick(closeModal)
						ui.PrimaryButton(tr("重试")).OnClick(func() {
							if u.snapshot().HasCandidate {
								u.InstallAsync()
							} else {
								u.CheckAsync()
							}
						})
					}
				})
			})
		})
	})
}

func updateProgressBox(snap func() updateSnapshot) {
	pct := func() int { return min(100, max(0, snap().Progress)) }
	ui.Column().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Radius(9),
		s.Background(marginStyle.Card), s.BorderWidth(1), s.BorderColor(marginStyle.Separator)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if snap().TotalBytes > 0 {
					return trf("正在下载更新包… %d%%", pct())
				}
				return tr("正在下载更新包…")
			}).Style(s.FontSize(12), s.FontWeight(500), s.SingleLine(true))
			ui.Spacer()
			ui.Text(func() string {
				sn := snap()
				switch {
				case sn.TotalBytes > 0:
					return formatUpdateBytes(sn.DownloadedBytes) + " / " + formatUpdateBytes(sn.TotalBytes)
				case sn.DownloadedBytes > 0:
					return formatUpdateBytes(sn.DownloadedBytes)
				}
				return ""
			}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(5), s.Radius(3), s.Background(marginStyle.FillStrong)).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Height(5), s.Radius(3), s.Background(s.Palette.Accent),
				s.Width(func() s.Length { return s.Percent(float32(pct())) }))
		})
	})
}

func ghostUpdateAction(label string) ui.Element {
	return ui.ButtonBase().
		Style(s.Height(26), s.Padding(0, spaceGroup), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(s.Palette.TextMuted),
			hoverFade(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text))).
		Label(label).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.SingleLine(true))
	})
}
