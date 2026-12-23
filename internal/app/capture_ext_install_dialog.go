package app

import (
	"path/filepath"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
		bumpRev(a.captureRev())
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
		Content:   ui.View(a.wordDlgRoot(a.captureInstallWizardView)),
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
	a.captureChanged()
}

func (a *App) captureInstallWizardView() {
	c := ui.Current()
	st := a.captureState()
	rev := a.captureRev()
	st.mu.Lock()
	initial := st.installBrowser
	st.mu.Unlock()
	if initial < installBrowserChrome || initial > installBrowserFirefox {
		initial = installBrowserChrome
	}
	browser := ui.NewSignal(initial)

	newlyPaired := func() bool {
		st.mu.Lock()
		base := st.installBaseClients
		st.mu.Unlock()
		return len(a.listCaptureClients()) > base
	}
	subLabel := func() string {
		rev.Get()
		switch browser.Get() {
		case installBrowserEdge:
			return tr("Microsoft Edge 浏览器")
		case installBrowserFirefox:
			if a.hasSignedFirefoxXPI() {
				return tr("Firefox 109+（官方签名 .xpi，拖入即可永久安装）")
			}
			return tr("Firefox 109+（未签名临时载入，建议优先用 Chrome / Edge）")
		}
		return tr("含 Arc / Brave 等 Chromium 浏览器")
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(spaceInset, spaceEdge), s.Gap(spacePair)).Children(func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Gap(spaceTight), s.Grow(1)).Children(func() {
					ui.Text(tr("选择你常用的浏览器")).Style(s.FontSize(13), s.FontWeight(s.Bold))
					ui.Text(subLabel).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Segmented(browser, "Chrome", "Edge", "Firefox").OnChange(func() {
					st.mu.Lock()
					st.installBrowser = browser.Peek()
					st.installErr = ""
					st.mu.Unlock()
				}).Style(s.FontSize(11.5))
			})

			type stepsKey struct{ rev, browser int }
			ui.DynamicOn(func() stepsKey { return stepsKey{rev.Get(), browser.Get()} }, func(k stepsKey) {
				st.mu.Lock()
				errMsg := st.installErr
				st.mu.Unlock()
				live := captureLive{snap: a.captureStatus(), pending: a.pendingCapturePairings(), newlyPaired: newlyPaired()}
				ui.Column().Style(s.Width(s.Fill), s.Gap(spacePair)).Children(func() {
					if k.browser == installBrowserFirefox {
						a.captureInstallFirefoxSteps(c, a.hasSignedFirefoxXPI(), live)
					} else {
						a.captureInstallChromiumSteps(c, k.browser == installBrowserEdge, live)
					}
					if errMsg != "" {
						ui.Text(errMsg).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
					}
				})
			})
		})

		ui.Row().Style(s.Padding(spacePair, spaceEdge), s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			a.settingsHint(tr("可随时从「工具 → 安装浏览器扩展…」再次打开"))
			ui.Spacer()
			ui.Button(func() string {
				rev.Get()
				if newlyPaired() {
					return tr("完成")
				}
				return tr("稍后再说")
			}).OnClick(a.closeCaptureInstallWizard)
		})
	})
}

type captureLive struct {
	snap        captureStatusSnapshot
	pending     []connector.PairingChallenge
	newlyPaired bool
}

var captureFieldStyle = s.Of(s.Gap(spaceGroup), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center))

func (a *App) captureInstallStepCard(num, title, hint string, highlight bool, body func()) {
	borderColor := s.Palette.Border
	if highlight {
		borderColor = s.Palette.Accent
	}
	ui.Column().Style(s.Padding(spacePair, spacePair), s.Gap(spaceGroup), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(borderColor)).Children(func() {
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Badge(num).Style(s.FontSize(10.5))
			ui.Text(title).Style(s.FontSize(settingsTextSize), s.FontWeight(s.Bold), s.Grow(1), s.Shrink(1))
		})
		if hint != "" {
			a.settingsHint(hint)
		}
		if body != nil {
			body()
		}
	})
}

func captureURLRow(c *ui.Context, url, toast string) {
	ui.Row().Style(captureFieldStyle, s.Padding(spaceGroup, spaceGroup)).Children(func() {
		ui.Text(url).Style(s.FontSize(12), s.Font("monospace"), s.Grow(1), s.SingleLine(true)).Selectable()
		ui.Button(tr("复制地址")).OnClick(func() {
			c.WriteClipboard(url)
			c.Toast(toast)
		})
	})
}

func (a *App) captureTargetRow(name, hint string, actions func()) {
	ui.Row().Style(captureFieldStyle, s.Padding(spaceGroup, spacePair)).Children(func() {
		ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1)).Children(func() {
			ui.Text(name).Style(s.FontSize(12), s.FontWeight(s.Bold), s.Font("monospace"))
			a.settingsHint(hint)
		})
		actions()
	})
}

func (a *App) captureWithChromeDir(fn func(dir string)) {
	dir, err := a.ensureCaptureChromeDir()
	if err != nil {
		a.setCaptureInstallErr(err.Error())
		return
	}
	fn(dir)
	a.setCaptureInstallErr("")
}

func (a *App) captureWithFirefoxTarget(fn func(path string)) {
	tgt, err := a.ensureCaptureFirefoxTarget()
	if err != nil {
		a.setCaptureInstallErr(err.Error())
		return
	}
	fn(tgt.Path)
	a.setCaptureInstallErr("")
}

func (a *App) captureInstallChromiumSteps(c *ui.Context, isEdge bool, live captureLive) {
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

	a.captureInstallStepCard(tr("第 1 步"), step1Title, step1Hint, false, func() {
		captureURLRow(c, extURL, tr("已复制地址，请粘贴到浏览器地址栏回车"))
	})

	a.captureInstallStepCard(tr("第 2 步"), step2Title, step2Hint, false, func() {
		a.captureTargetRow("chrome/", tr("内置 715 条规则 · 随 Gotero 自动更新"), func() {
			ui.PrimaryButton(revealLabel()).OnClick(func() {
				a.captureWithChromeDir(func(dir string) {
					a.revealPathInFinder(dir)
					c.Toast(tr("已打开扩展文件夹，直接拖进浏览器即可"))
				})
			})
			ui.Button(tr("复制路径")).OnClick(func() {
				a.captureWithChromeDir(func(dir string) {
					c.WriteClipboard(dir)
					c.Toast(tr("已复制扩展文件夹路径"))
				})
			})
		})
	})

	a.captureInstallStepCard(tr("第 3 步"), step3Title, "", len(live.pending) > 0, func() {
		a.captureInstallLiveStatus(live)
	})
}

func (a *App) captureInstallFirefoxSteps(c *ui.Context, signedXPI bool, live captureLive) {
	if signedXPI {
		a.captureInstallStepCard(tr("第 1 步"), tr("将已签名的扩展包直接拖进任意 Firefox 窗口"), tr("在弹窗中点击「添加」即可永久安装，重启 Firefox 不会失效。"), false, func() {
			a.captureTargetRow("gotero-capture.xpi", tr("AMO 非公开渠道签名 · 无需上架商店"), func() {
				ui.PrimaryButton(revealLabel()).OnClick(func() {
					a.captureWithFirefoxTarget(func(path string) {
						a.revealPathInFinder(path)
						c.Toast(tr("已选中扩展包，拖进 Firefox 窗口即可安装"))
					})
				})
			})
		})

		a.captureInstallStepCard(tr("第 2 步"), tr("点击工具栏「Gotero 抓取」图标完成配对"), "", len(live.pending) > 0, func() {
			a.captureInstallLiveStatus(live)
		})
		return
	}

	const debugURL = "about:debugging#/runtime/this-firefox"
	a.captureInstallStepCard(tr("第 1 步"), tr("在 Firefox 打开附加组件调试页"), tr("复制下方地址粘贴到 Firefox 地址栏并回车。"), false, func() {
		captureURLRow(c, debugURL, tr("已复制地址，请粘贴到 Firefox 地址栏回车"))
	})

	a.captureInstallStepCard(tr("第 2 步"), tr("点击「临时载入附加组件…」并选择 manifest.json"), tr("当前为未签名扩展，重启 Firefox 后会失效；日常使用建议优先选择 Edge 或 Chrome。"), false, func() {
		a.captureTargetRow("firefox/manifest.json", tr("内置 715 条规则 · 临时载入"), func() {
			ui.PrimaryButton(revealLabel()).OnClick(func() {
				a.captureWithFirefoxTarget(func(path string) {
					a.revealPathInFinder(path)
					c.Toast(trf("已选中 %s", filepath.Base(path)))
				})
			})
			ui.Button(tr("复制路径")).OnClick(func() {
				a.captureWithFirefoxTarget(func(path string) {
					c.WriteClipboard(path)
					c.Toast(tr("已复制 manifest.json 路径"))
				})
			})
		})
	})

	a.captureInstallStepCard(tr("第 3 步"), tr("点击工具栏「Gotero 抓取」图标完成配对"), "", len(live.pending) > 0, func() {
		a.captureInstallLiveStatus(live)
	})
}

func (a *App) captureInstallLiveStatus(live captureLive) {
	if len(live.pending) > 0 {
		p := live.pending[0]
		rem := captureCountdown(p.ExpiresAt)
		expired := func() bool { return rem.Get() <= 0 }
		clientDesc := p.Name
		if p.Browser != "" {
			clientDesc = trf("%s（%s）", p.Name, p.Browser)
		}
		a.settingsHint(tr("收到连接请求，请核对扩展弹窗中的 4 位确认码一致后允许连接："))
		ui.Row().Style(captureFieldStyle, s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup), s.BorderColor(s.Palette.Accent)).Children(func() {
			ui.Box().Style(s.Padding(spaceTight, spaceGroup), s.Radius(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Text(p.Code).Style(s.FontSize(20), s.FontWeight(s.Bold), s.Font("monospace"))
			})
			ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Text(clientDesc).Style(s.FontSize(12), s.FontWeight(s.Bold))
				ui.Text(func() string {
					if expired() {
						return tr("该配对请求已过期")
					}
					return captureRemainingText(rem.Get())
				}).Style(s.FontSize(11), s.Dynamic(func() s.Attr {
					if expired() {
						return s.TextColor(s.Palette.Danger)
					}
					return s.TextColor(s.Palette.TextMuted)
				}))
			})
			ui.Button(tr("拒绝")).OnClick(func() { a.rejectCapturePairing(p.PairID) })
			ui.PrimaryButton(tr("允许连接")).Disabled(expired).OnClick(func() { a.approveCapturePairing(p.PairID) })
		})
		return
	}

	if live.newlyPaired {
		c := ui.Current()
		ui.Row().Style(captureFieldStyle, s.Padding(spaceGroup, spacePair),
			s.BorderColor(func() s.Color { return margin(c.Theme()).OK })).Children(func() {
			ui.Badge(tr("已连接")).Style(s.FontSize(10.5))
			ui.Text(tr("浏览器扩展已配对成功，现在可以去网页保存文献了。")).Style(s.FontSize(12), s.Grow(1), s.Shrink(1))
		})
		return
	}

	if !live.snap.running {
		ui.Text(tr("本地抓取服务未运行：")+live.snap.statusMsg).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
		return
	}

	ui.Row().Style(captureFieldStyle, s.Padding(spaceGroup, spacePair)).Children(func() {
		ui.Badge(tr("等待连接")).Style(s.FontSize(10.5))
		ui.Text(trf("正在 %s 等待扩展发起连接，点击扩展图标后自动弹出 4 位确认码", live.snap.addr)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1))
	})
}
