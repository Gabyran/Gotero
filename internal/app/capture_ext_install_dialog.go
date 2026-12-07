//go:build mygo_v0_pending

package app

import (
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/extbundle"
)

const (
	installBrowserChrome = iota
	installBrowserEdge
	installBrowserFirefox
)

func (a *App) currentCaptureInstallWindow() *mygo.Window {
	st := a.existingCaptureState()
	if st == nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.installWin
}

func (a *App) openCaptureInstallWizard() {
	st := a.captureState()
	baseClients := len(a.listCaptureClients())
	st.mu.Lock()
	existing := st.installWin
	st.installErr = ""
	if existing == nil {
		st.installBaseClients = baseClients
	}
	st.mu.Unlock()

	if existing != nil {
		existing.Show()
		existing.Focus()
		existing.Invalidate()
		return
	}
	if a.win == nil {
		return
	}

	opts := mygo.WindowOptions{
		Title:     tr("安装「Gotero 抓取」浏览器扩展"),
		Width:     560,
		Height:    540,
		MinWidth:  520,
		MinHeight: 460,
		Content:   ui.View(a.captureInstallWizardView),
	}
	if a.settingsWin != nil {
		opts.Parent = a.settingsWin
		opts.Modal = true
	} else if a.win != nil {
		opts.Parent = a.win
		opts.Modal = true
	}
	w := mygo.NewWindow(opts)
	st.mu.Lock()
	st.installWin = w
	st.mu.Unlock()

	w.OnClosed(func() {
		st.mu.Lock()
		if st.installWin == w {
			st.installWin = nil
		}
		st.installErr = ""
		st.mu.Unlock()
	})
	w.Show()
	w.Focus()
}

func (a *App) closeCaptureInstallWizard() {
	st := a.existingCaptureState()
	if st == nil {
		return
	}
	st.mu.Lock()
	win := st.installWin
	st.mu.Unlock()
	if win != nil {
		win.Close()
	}
}

func (a *App) ensureCaptureChromeDir() (string, error) {
	st := a.captureState()
	st.mu.Lock()
	src := st.extSource
	st.mu.Unlock()
	if src != nil {
		return src.EnsureChromeDir(a.dir)
	}
	return extbundle.EnsureChromeDir(a.dir)
}

func (a *App) ensureCaptureFirefoxTarget() (extbundle.FirefoxTarget, error) {
	st := a.captureState()
	st.mu.Lock()
	src := st.extSource
	st.mu.Unlock()
	if src != nil {
		return src.EnsureFirefoxTarget(a.dir)
	}
	return extbundle.EnsureFirefoxTarget(a.dir)
}

func (a *App) hasSignedFirefoxXPI() bool {
	st := a.existingCaptureState()
	if st != nil {
		st.mu.Lock()
		src := st.extSource
		st.mu.Unlock()
		if src != nil {
			return src.HasSignedFirefoxXPI()
		}
	}
	return extbundle.HasSignedFirefoxXPI()
}

func (a *App) setCaptureInstallErr(msg string) {
	st := a.captureState()
	st.mu.Lock()
	st.installErr = msg
	st.mu.Unlock()
}

func (a *App) captureInstallWizardView(c *ui.Context) {
	t := c.Theme()
	st := a.captureState()
	st.mu.Lock()
	browser := st.installBrowser
	errMsg := st.installErr
	baseClients := st.installBaseClients
	st.mu.Unlock()
	if browser < installBrowserChrome || browser > installBrowserFirefox {
		browser = installBrowserChrome
	}

	snap := a.captureStatus()
	pending := a.pendingCapturePairings()
	clients := a.listCaptureClients()
	newlyPaired := len(clients) > baseClients
	firefoxSigned := a.hasSignedFirefoxXPI()

	subLabel := tr("含 Arc / Brave 等 Chromium 浏览器")
	switch browser {
	case installBrowserEdge:
		subLabel = tr("Microsoft Edge 浏览器")
	case installBrowserFirefox:
		if firefoxSigned {
			subLabel = tr("Firefox 109+（官方签名 .xpi，拖入即可永久安装）")
		} else {
			subLabel = tr("Firefox 109+（未签名临时载入，建议优先用 Chrome / Edge）")
		}
	}

	ui.Column(c).Fill().Children(func() {
		ui.Scroll(c).Fill().Padding(18, 20).Gap(12).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, tr("选择你常用的浏览器")).FontSize(13).Bold()
					a.settingsHint(c, subLabel)
				})
				if ui.Segmented(c.Key("capture-install-browser"), &browser, "Chrome", "Edge", "Firefox").FontSize(11.5).Changed() {
					st.mu.Lock()
					st.installBrowser = browser
					st.installErr = ""
					st.mu.Unlock()
				}
			})

			switch browser {
			case installBrowserFirefox:
				a.captureInstallFirefoxSteps(c, firefoxSigned, snap, pending, newlyPaired)
			default:
				a.captureInstallChromiumSteps(c, browser == installBrowserEdge, snap, pending, newlyPaired)
			}

			if errMsg != "" {
				ui.Text(c, errMsg).FontSize(11.5).TextColor(t.Danger)
			}
		})

		ui.Row(c).Padding(11, 20).Gap(10).AlignItems(ui.Center).Background(t.Surface).Border(1, t.Border).Children(func() {
			a.settingsHint(c, tr("可随时从「工具 → 安装浏览器扩展…」再次打开"))
			ui.Spacer(c)
			closeLabel := tr("稍后再说")
			if newlyPaired {
				closeLabel = tr("完成")
			}
			if ui.Button(c.Key("capture-install-close"), closeLabel).Clicked() {
				a.closeCaptureInstallWizard()
			}
		})
	})
}

func (a *App) captureInstallStepCard(c *ui.Context, key, num, title, hint string, highlight bool, body func()) {
	t := c.Theme()
	borderColor := t.Border
	if highlight {
		borderColor = t.Accent
	}
	ui.Column(c.Key(key)).Padding(11, 13).Gap(7).Radius(8).Background(t.Surface).Border(1, borderColor).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Badge(c, num).FontSize(10.5)
			ui.Text(c, title).FontSize(settingsTextSize).Bold().Grow(1)
		})
		if hint != "" {
			a.settingsHint(c, hint)
		}
		if body != nil {
			body()
		}
	})
}

func (a *App) captureInstallChromiumSteps(c *ui.Context, isEdge bool, snap captureStatusSnapshot, pending []connector.PairingChallenge, newlyPaired bool) {
	t := c.Theme()
	extURL := "chrome://extensions"
	step1Title := tr("打开扩展管理页，开启右上角「开发者模式」")
	step1Hint := tr("复制下方地址粘贴到浏览器地址栏并回车，再打开右上角开关。")
	step2Title := tr("把扩展文件夹直接拖进刚打开的浏览器页面")
	step2Hint := tr("无需手动解压或翻目录；也可点页面左上角「加载已解压的扩展程序」选择该文件夹。")
	step3Title := tr("点击浏览器右上角「Gotero 抓取」图标完成配对")
	if isEdge {
		extURL = "edge://extensions"
		step1Title = tr("打开 Edge 扩展页，开启左侧「开发人员模式」")
		step1Hint = tr("复制下方地址粘贴到 Edge 地址栏并回车，打开「开发人员模式」开关。")
		step2Title = tr("把扩展文件夹直接拖进 Edge 扩展页窗口")
		step2Hint = tr("Edge 与 Chrome 共用同一份扩展目录；拖入后浏览器会立即安装生效。")
		step3Title = tr("点击工具栏「Gotero 抓取」图标完成配对")
	}

	a.captureInstallStepCard(c, "capture-step-1", tr("第 1 步"), step1Title, step1Hint, false, func() {
		ui.Row(c).Padding(6, 10).Gap(8).Radius(6).Background(t.Background).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
			ui.Text(c, extURL).FontSize(12).Font("monospace").Grow(1).SingleLine().Selectable()
			if ui.Button(c.Key("capture-copy-url"), tr("复制地址")).Clicked() {
				c.WriteClipboard(extURL)
				c.Toast(tr("已复制地址，请粘贴到浏览器地址栏回车"))
			}
		})
	})

	a.captureInstallStepCard(c, "capture-step-2", tr("第 2 步"), step2Title, step2Hint, false, func() {
		ui.Row(c).Padding(8, 10).Gap(8).Radius(6).Background(t.Background).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, "chrome/").FontSize(12).Bold().Font("monospace")
				a.settingsHint(c, tr("内置 715 条规则 · 随 Gotero 自动更新"))
			})
			if ui.PrimaryButton(c.Key("capture-reveal-ext"), revealLabel()).Clicked() {
				dir, err := a.ensureCaptureChromeDir()
				if err != nil {
					a.setCaptureInstallErr(err.Error())
				} else {
					a.setCaptureInstallErr("")
					a.revealPathInFinder(dir)
					c.Toast(tr("已打开扩展文件夹，直接拖进浏览器即可"))
				}
			}
			if ui.Button(c.Key("capture-copy-path"), tr("复制路径")).Clicked() {
				dir, err := a.ensureCaptureChromeDir()
				if err != nil {
					a.setCaptureInstallErr(err.Error())
				} else {
					a.setCaptureInstallErr("")
					c.WriteClipboard(dir)
					c.Toast(tr("已复制扩展文件夹路径"))
				}
			}
		})
	})

	a.captureInstallStepCard(c, "capture-step-3", tr("第 3 步"), step3Title, "", len(pending) > 0, func() {
		a.captureInstallLiveStatus(c, snap, pending, newlyPaired)
	})
}

func (a *App) captureInstallFirefoxSteps(c *ui.Context, signedXPI bool, snap captureStatusSnapshot, pending []connector.PairingChallenge, newlyPaired bool) {
	t := c.Theme()
	if signedXPI {
		a.captureInstallStepCard(c, "capture-ff-step-1", tr("第 1 步"), tr("将已签名的扩展包直接拖进任意 Firefox 窗口"), tr("在弹窗中点击「添加」即可永久安装，重启 Firefox 不会失效。"), false, func() {
			ui.Row(c).Padding(8, 10).Gap(8).Radius(6).Background(t.Background).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, "gotero-capture.xpi").FontSize(12).Bold().Font("monospace")
					a.settingsHint(c, tr("AMO 非公开渠道签名 · 无需上架商店"))
				})
				if ui.PrimaryButton(c.Key("capture-ff-reveal-xpi"), revealLabel()).Clicked() {
					tgt, err := a.ensureCaptureFirefoxTarget()
					if err != nil {
						a.setCaptureInstallErr(err.Error())
					} else {
						a.setCaptureInstallErr("")
						a.revealPathInFinder(tgt.Path)
						c.Toast(tr("已选中扩展包，拖进 Firefox 窗口即可安装"))
					}
				}
			})
		})

		a.captureInstallStepCard(c, "capture-ff-step-2", tr("第 2 步"), tr("点击工具栏「Gotero 抓取」图标完成配对"), "", len(pending) > 0, func() {
			a.captureInstallLiveStatus(c, snap, pending, newlyPaired)
		})
		return
	}

	const debugURL = "about:debugging#/runtime/this-firefox"
	a.captureInstallStepCard(c, "capture-ff-step-1", tr("第 1 步"), tr("在 Firefox 打开附加组件调试页"), tr("复制下方地址粘贴到 Firefox 地址栏并回车。"), false, func() {
		ui.Row(c).Padding(6, 10).Gap(8).Radius(6).Background(t.Background).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
			ui.Text(c, debugURL).FontSize(12).Font("monospace").Grow(1).SingleLine().Selectable()
			if ui.Button(c.Key("capture-ff-copy-url"), tr("复制地址")).Clicked() {
				c.WriteClipboard(debugURL)
				c.Toast(tr("已复制地址，请粘贴到 Firefox 地址栏回车"))
			}
		})
	})

	a.captureInstallStepCard(c, "capture-ff-step-2", tr("第 2 步"), tr("点击「临时载入附加组件…」并选择 manifest.json"), tr("当前为未签名扩展，重启 Firefox 后会失效；日常使用建议优先选择 Edge 或 Chrome。"), false, func() {
		ui.Row(c).Padding(8, 10).Gap(8).Radius(6).Background(t.Background).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, "firefox/manifest.json").FontSize(12).Bold().Font("monospace")
				a.settingsHint(c, tr("内置 715 条规则 · 临时载入"))
			})
			if ui.PrimaryButton(c.Key("capture-ff-reveal-manifest"), revealLabel()).Clicked() {
				tgt, err := a.ensureCaptureFirefoxTarget()
				if err != nil {
					a.setCaptureInstallErr(err.Error())
				} else {
					a.setCaptureInstallErr("")
					a.revealPathInFinder(tgt.Path)
					c.Toast(trf("已选中 %s", filepath.Base(tgt.Path)))
				}
			}
			if ui.Button(c.Key("capture-ff-copy-path"), tr("复制路径")).Clicked() {
				tgt, err := a.ensureCaptureFirefoxTarget()
				if err != nil {
					a.setCaptureInstallErr(err.Error())
				} else {
					a.setCaptureInstallErr("")
					c.WriteClipboard(tgt.Path)
					c.Toast(tr("已复制 manifest.json 路径"))
				}
			}
		})
	})

	a.captureInstallStepCard(c, "capture-ff-step-3", tr("第 3 步"), tr("点击工具栏「Gotero 抓取」图标完成配对"), "", len(pending) > 0, func() {
		a.captureInstallLiveStatus(c, snap, pending, newlyPaired)
	})
}

func (a *App) captureInstallLiveStatus(c *ui.Context, snap captureStatusSnapshot, pending []connector.PairingChallenge, newlyPaired bool) {
	t := c.Theme()
	if len(pending) > 0 {
		p := pending[0]
		rem := int(time.Until(p.ExpiresAt).Seconds())
		expired := rem <= 0
		if !expired {
			c.After(time.Second)
		}
		clientDesc := p.Name
		if p.Browser != "" {
			clientDesc = trf("%s（%s）", p.Name, p.Browser)
		}
		a.settingsHint(c, tr("收到连接请求，请核对扩展弹窗中的 4 位确认码一致后允许连接："))
		ui.Row(c.Key("capture-wizard-pair-"+p.PairID)).Padding(8, 10).Gap(10).Radius(6).Background(t.Background).Border(1, t.Accent).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Padding(4, 10).Radius(6).Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Text(c, p.Code).FontSize(20).Bold().Font("monospace")
			})
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, clientDesc).FontSize(12).Bold()
				if expired {
					ui.Text(c, tr("该配对请求已过期")).FontSize(11).TextColor(t.Danger)
				} else {
					a.settingsHint(c, captureRemainingText(rem))
				}
			})
			if ui.Button(c.Key("capture-wizard-reject-"+p.PairID), tr("拒绝")).Clicked() {
				a.rejectCapturePairing(p.PairID)
			}
			if ui.PrimaryButton(c.Key("capture-wizard-approve-"+p.PairID), tr("允许连接")).Disabled(expired).Clicked() {
				a.approveCapturePairing(p.PairID)
			}
		})
		return
	}

	if newlyPaired {
		ui.Row(c).Padding(8, 10).Gap(8).Radius(6).Background(t.Background).Border(1, t.Success).AlignItems(ui.Center).Children(func() {
			ui.Badge(c, tr("已连接")).FontSize(10.5)
			ui.Text(c, tr("浏览器扩展已配对成功，现在可以去网页保存文献了。")).FontSize(12).Grow(1)
		})
		return
	}

	if !snap.running {
		ui.Text(c, tr("本地抓取服务未运行：")+snap.statusMsg).FontSize(11.5).TextColor(t.Danger)
		return
	}

	ui.Row(c).Padding(7, 10).Gap(8).Radius(6).Background(t.Background).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
		ui.Badge(c, tr("等待连接")).FontSize(10.5)
		a.settingsHint(c, trf("正在 %s 等待扩展发起连接，点击扩展图标后自动弹出 4 位确认码", snap.addr))
	})
}
