package app

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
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

type updateMarkdownCache struct {
	src  string
	body *html.Node
}

// renderUpdateChangelog 用原生 aiMarkdown 渲染结构化更新日志，按原文内容缓存 AST 避免每帧重复解析。
func renderUpdateChangelog(c *ui.Context, key, notes string, maxH float32) {
	t := c.Theme()
	m := margin(t)
	trimmed := strings.TrimSpace(notes)

	sc := ui.Scroll(c.Key(key + "-scroll")).FillWidth().MaxHeight(maxH)
	cache := ui.Local(sc, "cl-ast", func() updateMarkdownCache { return updateMarkdownCache{} })
	if trimmed != "" && cache.src != trimmed {
		cache.src = trimmed
		cache.body = parseAIMarkdown(trimmed)
	}

	sc.Children(func() {
		ui.Box(c).FillWidth().Padding(13, 15).Radius(9).Background(m.Card).Border(1, m.Separator).Children(func() {
			if trimmed == "" || cache.body == nil {
				ui.Text(c, tr("此版本未提供更新日志。")).FontSize(12).LineHeight(1.5).TextColor(t.TextMuted)
				return
			}
			md := &aiMarkdown{
				key:  key + "-md",
				size: 12.5,
				line: 19,
				gap:  7,
			}
			md.render(c, cache.body)
		})
	})
}

// updatePill 在顶栏最右侧渲染常驻更新胶囊（参考 Magpie 轻透极简风格：↑ 更新 / 下载中 % / 重启更新 / 更新失败）。
// 点击胶囊展开居中的 Changelog 预告弹层；悬停右上角外侧浮出 × 或右键可暂缓 3 天提醒。
func (a *App) updatePill(c *ui.Context) {
	u := a.updater()
	snap := u.snapshot()
	if !snap.PillVisible {
		return
	}

	t := c.Theme()
	m := margin(t)
	ver := formatUpdateVersion(snap.AvailableVersion)

	iconName := "arrow-up"
	label := tr("更新")
	tooltip := tr("点击查看更新日志")
	bg := t.Accent.Alpha(0.08)
	borderCol := t.Accent.Alpha(0.24)
	fg := t.Accent
	hoverBg := t.Accent
	hoverFg := ui.Hex("#ffffff")
	if t.Dark {
		bg = t.Accent.Alpha(0.13)
		borderCol = t.Accent.Alpha(0.28)
		hoverFg = ui.Hex("#111318")
	}

	switch snap.Status {
	case updateAvailable:
		if ver != "" {
			tooltip = trf("发现新版本 %s · 点击查看更新日志", ver)
		}
	case updateDownloading:
		iconName = "download"
		if snap.TotalBytes > 0 {
			label = trf("下载中 %d%%", snap.Progress)
		} else {
			label = tr("下载中…")
		}
		if ver != "" {
			tooltip = trf("正在下载 %s · 点击查看进度与更新日志", ver)
		}
	case updateReadyToRelaunch:
		iconName = "rotate-cw"
		label = tr("重启更新")
		bg = m.OK.Alpha(0.12)
		borderCol = m.OK.Alpha(0.30)
		fg = m.OK
		hoverBg = m.OK
		hoverFg = ui.Hex("#ffffff")
		if t.Dark {
			bg = m.OK.Alpha(0.15)
			borderCol = m.OK.Alpha(0.34)
		}
		if ver != "" {
			tooltip = trf("新版本 %s 已安装 · 点击查看更新日志或立即重启", ver)
		}
	case updateError:
		iconName = "circle-alert"
		label = tr("更新失败")
		bg = t.Danger.Alpha(0.12)
		borderCol = t.Danger.Alpha(0.30)
		fg = t.Danger
		hoverBg = t.Danger
		hoverFg = ui.Hex("#ffffff")
		if t.Dark {
			bg = t.Danger.Alpha(0.16)
			borderCol = t.Danger.Alpha(0.34)
		}
		if snap.ErrorMessage != "" {
			tooltip = tr("更新未能完成：") + snap.ErrorMessage
		}
	}

	canSnooze := snap.Status == updateAvailable || snap.Status == updateError

	wrap := ui.Row(c.Key("update-pill-wrap")).AlignItems(ui.Center).Shrink(0)
	wrapHovered := wrap.Hovered()
	hideClicked := false

	wrap.Children(func() {
		pill := ui.ButtonBase(c.Key("update-pill")).
			Height(22).Padding(0, 9, 0, 7).Gap(4).Radius(999).
			AlignItems(ui.Center).Justify(ui.Center).
			Label(label).Tooltip(tooltip)

		pillHovered := pill.Hovered() && snap.Status != updateDownloading
		curBg, curFg, curBorder := bg, fg, borderCol
		if pillHovered {
			curBg = hoverBg
			curFg = hoverFg
			curBorder = ui.Transparent
		}
		pill.Background(curBg).Border(1, curBorder)
		hoverFade(pill, pillHovered)

		pill.Children(func() {
			ui.Icon(c, icons.Get(iconName)).FontSize(11).TextColor(curFg).Shrink(0)
			ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(curFg).SingleLine()
		})

		pill.PopoverMenu(func(menu *ui.Menu) {
			if menu.Item(tr("查看更新日志")).Chosen() {
				u.OpenChangelogModal()
			}
			if canSnooze && menu.Item(tr("3 天内不再提示")).Chosen() {
				_ = u.SnoozePill()
			}
			if snap.Status == updateAvailable && menu.Item(tr("跳过此版本")).Chosen() {
				_ = u.SkipAvailableVersion()
			}
			menu.Separator()
			if menu.Item(tr("关于 gotero…")).Chosen() {
				u.openAbout()
			}
		})

		if canSnooze && wrapHovered {
			hide := ui.ButtonBase(c.Key("update-pill-hide")).
				Absolute().Top(-5).Right(-5).Size(14, 14).Radius(7).
				AlignItems(ui.Center).Justify(ui.Center).
				Background(m.Card).Border(1, m.SeparatorStrong).
				Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.14)).
				Label(tr("3 天内不再提示")).Tooltip(tr("3 天内不再提示"))
			hideCol := t.TextMuted
			if hide.Hovered() {
				hideCol = t.Text
			}
			hide.Children(func() {
				ui.Icon(c, icons.Get("x")).FontSize(8.5).TextColor(hideCol)
			})
			if hide.Clicked() {
				hideClicked = true
				_ = u.SnoozePill()
			}
		}

		if !hideClicked && pill.Clicked() {
			a.whatsNew.open = false
			u.OpenChangelogModal()
		}
	})
}

// updateToast 挂载主窗口与阅读器标签页共用的更新预告（Changelog）与更新后开屏弹层。
// 原右下角浮动 Toast 已替换为顶栏常驻更新胶囊（updatePill）+ 本预告弹层。
func (a *App) updateToast(c *ui.Context) {
	a.updateChangelogModal(c)
	a.whatsNewModal(c)
}

func (a *App) updateChangelogModal(c *ui.Context) {
	u := a.updater()
	snap := u.snapshot()
	validStatus := snap.Status == updateAvailable || snap.Status == updateDownloading || snap.Status == updateReadyToRelaunch || snap.Status == updateError
	wantOpen := snap.ModalOpen && validStatus
	if snap.ModalOpen && !validStatus {
		u.CloseChangelogModal()
	}
	u.uiModalOpen = wantOpen

	t := c.Theme()
	m := margin(t)
	w, h := c.Size()
	modalW := min(float32(560), max(float32(360), w-48))
	modalH := min(float32(600), max(float32(320), h-56))
	notesMaxH := max(float32(140), modalH-260)

	shadowCol := ui.RGBA(17, 19, 24, 0.24)
	if t.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.55)
	}

	curVer := formatUpdateVersion(appVersion())
	targetVer := formatUpdateVersion(snap.AvailableVersion)

	title := tr("发现新版本")
	switch snap.Status {
	case updateAvailable:
		if targetVer != "" {
			title = trf("更新至 %s", targetVer)
		}
	case updateDownloading:
		if targetVer != "" {
			title = trf("正在下载 %s", targetVer)
		} else {
			title = tr("正在下载更新…")
		}
	case updateReadyToRelaunch:
		if targetVer != "" {
			title = trf("%s 已就绪", targetVer)
		} else {
			title = tr("新版本已就绪")
		}
	case updateError:
		title = tr("更新未能完成")
	}

	marginDialog(c, &u.uiModalOpen, motionDimAlpha, func(_, panel ui.Element) {
		panel.Width(modalW).MaxHeight(modalH).Padding(0).Gap(0).Radius(12).
			Background(t.Background).Border(1, m.SeparatorStrong).
			Shadow(0, 12, 32, 0, shadowCol).Label(title)

		ui.Column(c).FillWidth().Children(func() {
			// 1. Header：官方 Gotero 图标 + 标题 + 版本跃迁行 + 关闭按钮
			ui.Row(c).FillWidth().Padding(18, 20, 14, 20).Gap(12).AlignItems(ui.Start).
				BorderWidth(0, 0, 1, 0).BorderColor(m.Separator).Children(func() {
				ui.Image(c, goteroAppIconBitmap()).Size(44, 44).Radius(10).Fit(ui.Contain).Shrink(0).Label("gotero")

				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, title).FontSize(16).FontWeight(600).LineHeight(1.25).TextColor(t.Text).SingleLine()
						if snap.Status == updateReadyToRelaunch {
							ui.Box(c).Padding(2, 7).Radius(999).Background(m.OK.Alpha(0.12)).Border(1, m.OK.Alpha(0.30)).Children(func() {
								ui.Text(c, tr("重启后生效")).FontSize(10.5).FontWeight(500).TextColor(m.OK).SingleLine()
							})
						} else if isPrereleaseVersion(snap.AvailableVersion) {
							ui.Box(c).Padding(2, 7).Radius(999).Background(m.Fill).Border(1, m.Separator).Children(func() {
								ui.Text(c, tr("测试版")).FontSize(10.5).TextColor(m.InkSecondary).SingleLine()
							})
						}
					})

					ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
						if curVer != "" && targetVer != "" {
							ui.Text(c, curVer).FontSize(12).TextColor(m.InkTertiary).Strikethrough().SingleLine()
							ui.Text(c, "→").FontSize(12).TextColor(m.InkTertiary).SingleLine()
							toCol := t.Accent
							if snap.Status == updateReadyToRelaunch {
								toCol = m.OK
							}
							ui.Text(c, targetVer).FontSize(12).FontWeight(600).TextColor(toCol).SingleLine()
						}
						if !snap.ReleaseDate.IsZero() {
							ui.Text(c, "·").FontSize(12).TextColor(m.InkTertiary).SingleLine()
							ui.Text(c, trf("%s 发布", snap.ReleaseDate.Local().Format("2006-01-02"))).FontSize(12).TextColor(t.TextMuted).SingleLine()
						}
						if snap.TotalBytes > 0 {
							ui.Text(c, "·").FontSize(12).TextColor(m.InkTertiary).SingleLine()
							ui.Text(c, formatUpdateBytes(snap.TotalBytes)).FontSize(12).TextColor(t.TextMuted).SingleLine()
						}
					})
				})

				closeBtn := ui.ButtonBase(c.Key("update-modal-close")).Padding(4).Radius(6).Label(tr("关闭")).Tooltip(tr("关闭"))
				if closeBtn.Hovered() {
					closeBtn.Background(t.SurfaceHover)
				}
				closeBtn.Children(func() {
					ui.Icon(c, icons.Get("x")).FontSize(14).TextColor(t.TextMuted)
				})
				if closeBtn.Clicked() {
					u.uiModalOpen = false
				}
			})

			// 2. Body：进度条/错误提示 + 可滚动结构化 Changelog
			ui.Column(c).FillWidth().Padding(14, 20, 16, 20).Gap(12).Children(func() {
				if snap.Status == updateDownloading {
					updateProgressBox(c, snap)
				}
				if snap.Status == updateError {
					errText := snap.ErrorMessage
					if errText == "" {
						errText = tr("更新未能完成，请稍后重试")
					}
					ui.Row(c).FillWidth().Padding(10, 12).Gap(8).Radius(8).AlignItems(ui.Center).
						Background(t.Danger.Alpha(0.10)).Border(1, t.Danger.Alpha(0.32)).Children(func() {
						ui.Icon(c, icons.Get("circle-alert")).FontSize(14).TextColor(t.Danger).Shrink(0)
						ui.Text(c, errText).FontSize(12).LineHeight(1.45).TextColor(t.Danger).Grow(1).Shrink(1).MinWidth(0)
					})
				}
				renderUpdateChangelog(c, "update-modal-cl", snap.ReleaseNotes, notesMaxH)
			})

			// 3. Footer：按当前状态提供明确操作
			ui.Row(c).FillWidth().Padding(12, 20, 14, 20).Gap(8).AlignItems(ui.Center).
				Background(m.Margin).BorderWidth(1, 0, 0, 0).BorderColor(m.Separator).Children(func() {
				switch snap.Status {
				case updateAvailable:
					if ghostUpdateAction(c, "update-modal-skip", tr("跳过此版本")).Clicked() {
						_ = u.SkipAvailableVersion()
						u.uiModalOpen = false
					}
					if ghostUpdateAction(c, "update-modal-snooze", tr("3 天后再提醒")).Clicked() {
						_ = u.SnoozePill()
						u.uiModalOpen = false
					}
					ui.Spacer(c)
					if ui.Button(c.Key("update-modal-later"), tr("稍后")).Clicked() {
						u.uiModalOpen = false
					}
					if ui.PrimaryButton(c.Key("update-modal-install"), tr("下载并安装")).Clicked() {
						u.InstallAsync()
					}
				case updateDownloading:
					ui.Text(c, tr("关闭窗口后将在后台继续下载，顶栏可随时查看进度")).FontSize(11.5).TextColor(t.TextMuted).Grow(1).Shrink(1).MinWidth(0)
					if ui.Button(c.Key("update-modal-bg"), tr("后台继续下载")).Clicked() {
						u.uiModalOpen = false
					}
				case updateReadyToRelaunch:
					ui.Text(c, tr("已打开的标签页与阅读进度将自动恢复")).FontSize(11.5).TextColor(t.TextMuted).Grow(1).Shrink(1).MinWidth(0)
					if ui.Button(c.Key("update-modal-later-restart"), tr("稍后重启")).Clicked() {
						u.uiModalOpen = false
					}
					if ui.PrimaryButton(c.Key("update-modal-relaunch"), tr("立即重启以应用更新")).Clicked() {
						u.Relaunch()
					}
				case updateError:
					if ghostUpdateAction(c, "update-modal-err-snooze", tr("3 天后再提醒")).Clicked() {
						_ = u.SnoozePill()
						u.uiModalOpen = false
					}
					ui.Spacer(c)
					if ui.Button(c.Key("update-modal-err-close"), tr("关闭")).Clicked() {
						u.uiModalOpen = false
					}
					if ui.PrimaryButton(c.Key("update-modal-retry"), tr("重试")).Clicked() {
						if snap.HasCandidate {
							u.InstallAsync()
						} else {
							u.CheckAsync()
						}
					}
				}
			})
		})
	})

	if wantOpen && !u.uiModalOpen {
		u.CloseChangelogModal()
	}
}

func updateProgressBox(c *ui.Context, snap updateSnapshot) {
	t := c.Theme()
	m := margin(t)
	pct := snap.Progress
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	statusLine := tr("正在下载更新包…")
	if snap.TotalBytes > 0 {
		statusLine = trf("正在下载更新包… %d%%", pct)
	}
	bytesLine := ""
	if snap.TotalBytes > 0 {
		bytesLine = formatUpdateBytes(snap.DownloadedBytes) + " / " + formatUpdateBytes(snap.TotalBytes)
	} else if snap.DownloadedBytes > 0 {
		bytesLine = formatUpdateBytes(snap.DownloadedBytes)
	}

	ui.Column(c).FillWidth().Padding(10, 14).Gap(7).Radius(9).
		Background(m.Card).Border(1, m.Separator).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, statusLine).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine()
			ui.Spacer(c)
			if bytesLine != "" {
				ui.Text(c, bytesLine).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
		})
		ui.Box(c).FillWidth().Height(5).Radius(3).Background(m.FillStrong).Children(func() {
			if pct > 0 {
				ui.Box(c).Absolute().Left(0).Top(0).Height(5).Radius(3).WidthPercent(float32(pct)).Background(t.Accent)
			}
		})
	})
}

func ghostUpdateAction(c *ui.Context, key, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(26).Padding(0, 8).Radius(6).
		AlignItems(ui.Center).Justify(ui.Center).Label(label)
	fg := t.TextMuted
	if b.Hovered() {
		b.Background(t.SurfaceHover)
		fg = t.Text
	}
	hoverFade(b, b.Hovered())
	b.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
	})
	return b
}
