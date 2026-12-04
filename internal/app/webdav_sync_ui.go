package app

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/sync"
)

type webdavIntervalChoice struct {
	sec   int
	label string
}

var webdavIntervalChoices = []webdavIntervalChoice{
	{sec: 60, label: "每 1 分钟"},
	{sec: 300, label: "每 5 分钟"},
	{sec: 900, label: "每 15 分钟"},
	{sec: 1800, label: "每 30 分钟"},
}

func webdavIntervalOptionLabels() []string {
	out := make([]string, len(webdavIntervalChoices))
	for i, ch := range webdavIntervalChoices {
		out[i] = tr(ch.label)
	}
	return out
}

func webdavIntervalOptionLabel(sec int) string {
	for _, ch := range webdavIntervalChoices {
		if ch.sec == sec {
			return tr(ch.label)
		}
	}
	return tr(webdavIntervalChoices[1].label)
}

func webdavIntervalSecFromLabel(label string) int {
	for _, ch := range webdavIntervalChoices {
		if ch.label == label || tr(ch.label) == label {
			return ch.sec
		}
	}
	return defaultWebDAVIntervalSec
}

type webdavUISnapshot struct {
	busy             bool
	phaseText        string
	verifyMsg        string
	verifyKind       int
	syncMsg          string
	syncKind         int
	remoteHasData    bool
	wizardOpen       bool
	conflicts        []store.WebDAVConflict
	expandedConflict int64
}

type webdavPaneUIState struct {
	editingServer bool
	conflictsOpen bool
	dangerOpen    bool
}

func (a *App) webdavSnapshotUI() webdavUISnapshot {
	s := &a.webdavSync
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]store.WebDAVConflict, len(s.conflicts))
	copy(cp, s.conflicts)
	return webdavUISnapshot{
		busy:             s.busy,
		phaseText:        s.phaseText,
		verifyMsg:        s.verifyMsg,
		verifyKind:       s.verifyKind,
		syncMsg:          s.syncMsg,
		syncKind:         s.syncKind,
		remoteHasData:    s.remoteHasData,
		wizardOpen:       s.wizardOpen,
		conflicts:        cp,
		expandedConflict: s.expandedConflict,
	}
}

func (a *App) webdavSettingsPane(c *ui.Context) {
	if a.st == nil {
		return
	}
	a.webdavLoadState()
	t := c.Theme()
	s := &a.webdavSync
	snap := a.webdavSnapshotUI()
	enabled := a.webdavEnabled()

	root := ui.Column(c.Key("webdav-pane-root")).Gap(12)
	uiState := ui.Local(root, "webdav-pane-ui", func() webdavPaneUIState {
		return webdavPaneUIState{}
	})

	root.Children(func() {
		a.settingsHead(c, tr("同步"), tr("用坚果云、Nextcloud 这类 WebDAV 网盘，在几台电脑之间同步整个文库。"))

		a.webdavStatusCard(c, t, enabled, snap)

		normURL := normalizeWebDAVURL(s.urlInput)
		localCount := a.webdavLocalObjectCount()
		showWizard := !a.webdavFirstSyncDone(normURL) &&
			(snap.wizardOpen || (enabled && normURL != "" && (snap.remoteHasData || localCount > 0)))
		if showWizard {
			a.webdavFirstSyncWizardCard(c, t, enabled, normURL, localCount, snap)
		}

		if len(snap.conflicts) > 0 || uiState.conflictsOpen {
			a.webdavConflictsCard(c, t, snap, uiState)
		}

		a.webdavServerCard(c, t, enabled, normURL, snap, uiState)
		a.webdavDangerCard(c, t, enabled, snap, uiState)
	})
}

func (a *App) webdavStatusCard(c *ui.Context, t *ui.Theme, enabled bool, snap webdavUISnapshot) {
	s := &a.webdavSync
	lastAt := strings.TrimSpace(a.st.Pref(prefWebDAVLastSyncAt, ""))
	lastSummary := strings.TrimSpace(a.st.Pref(prefWebDAVLastSummary, ""))
	if lastSummary == "" {
		lastSummary = tr("上传 0 · 下载 0 · 跳过 0 · 附件 0 个")
	}
	hasURL := strings.TrimSpace(s.urlInput) != ""

	var (
		dotColor   = t.TextMuted
		dotHollow  = false
		title      string
		desc       string
		descColor  = t.TextMuted
	)

	switch {
	case snap.busy:
		dotColor = t.Accent
		title = snap.phaseText
		if title == "" {
			title = tr("正在同步…")
		}
		if lastAt != "" {
			desc = lastAt + " · " + lastSummary
		} else {
			desc = tr("请稍候…")
		}
	case snap.syncKind == webdavMsgErr && snap.syncMsg != "":
		dotColor = t.Danger
		title = tr("同步失败")
		desc = snap.syncMsg
		descColor = t.Danger
	case snap.verifyKind == webdavMsgErr && snap.verifyMsg != "":
		dotColor = t.Danger
		title = tr("连接失败")
		desc = snap.verifyMsg
		descColor = t.Danger
	case snap.syncKind == webdavMsgWarn && snap.syncMsg != "":
		dotColor = t.Warning
		title = tr("需要确认首次同步方式")
		desc = snap.syncMsg
		descColor = t.Warning
	case !enabled:
		dotHollow = true
		title = tr("同步未开启")
		if snap.verifyKind == webdavMsgOK && snap.verifyMsg != "" {
			dotColor = t.Success
			dotHollow = false
			desc = snap.verifyMsg
			descColor = t.Success
		} else if lastAt != "" {
			desc = lastAt + " · " + lastSummary
		} else {
			desc = tr("打开下方「在这台电脑上同步」后即可自动或手动同步")
		}
	case lastAt != "":
		dotColor = t.Success
		title = tr("已同步")
		desc = lastAt + " · " + lastSummary
		if snap.syncKind == webdavMsgOK && snap.syncMsg != "" && !strings.HasPrefix(snap.syncMsg, tr("同步完成")) {
			desc = snap.syncMsg
		}
	case snap.verifyKind == webdavMsgOK && snap.verifyMsg != "":
		dotColor = t.Success
		title = tr("连接成功")
		desc = snap.verifyMsg
		descColor = t.Success
	default:
		dotHollow = true
		title = tr("尚未同步")
		if hasURL {
			desc = tr("点右侧「立即同步」开始同步，或先验证网盘连接")
		} else {
			desc = tr("请先在下方填写网盘地址、用户名与应用密码")
		}
	}

	a.settingsCard(c, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(11, 14).MinHeight(48).Children(func() {
			ui.Column(c).Gap(3).Grow(1).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
					dot := ui.Box(c).Size(7, 7).Radius(4).Shrink(0)
					if dotHollow {
						dot.BorderWidth(1.5).BorderColor(dotColor)
					} else {
						dot.Background(dotColor)
					}
					ui.Text(c, title).FontSize(13.5).FontWeight(500)
				})
				if desc != "" {
					ui.Text(c, desc).FontSize(settingsRowDesc).TextColor(descColor)
				}
			})

			if ui.PrimaryButton(c.Key("webdav-sync-now"), "").
				Disabled(!enabled || snap.busy || !hasURL).
				Children(func() {
					ui.Icon(c, icons.Get("refresh-cw")).FontSize(13)
					ui.Text(c, tr("立即同步")).SingleLine()
				}).
				Clicked() {
				a.webdavSyncNow()
			}
		})

		a.settingsRowSep(c)

		auto := a.webdavAutoEnabled()
		ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(40).Children(func() {
			labelEl := a.settingsRowText(c, tr("自动同步"), tr("在后台定时同步，不用手动点"))
			if enabled {
				labelEl.Cursor(ui.CursorPointer)
			}
			if labelEl.Clicked() && enabled {
				auto = !auto
				a.setBoolPref(prefWebDAVAuto, auto)
				a.wakeWebDAVSyncScheduler()
			}

			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				labels := webdavIntervalOptionLabels()
				s.intervalLabel = webdavIntervalOptionLabel(a.webdavIntervalSec())
				if ui.Select(c.Key("webdav-interval"), &s.intervalLabel, labels).
					FontSize(settingsTextSize).
					Width(132).
					Label(tr("定时同步间隔")).
					Disabled(!enabled || !auto).
					Changed() {
					sec := webdavIntervalSecFromLabel(s.intervalLabel)
					_ = a.st.SetPref(prefWebDAVIntervalSec, strconv.Itoa(sec))
					a.wakeWebDAVSyncScheduler()
				}

				if ui.Switch(c.Key("webdav-auto"), &auto).
					Label(tr("自动同步")).
					Disabled(!enabled).
					Changed() {
					a.setBoolPref(prefWebDAVAuto, auto)
					a.wakeWebDAVSyncScheduler()
				}
			})
		})
	})
}

func (a *App) webdavFirstSyncWizardCard(c *ui.Context, t *ui.Theme, enabled bool, normURL string, localCount int, snap webdavUISnapshot) {
	s := &a.webdavSync
	if s.wizardChoice == "" {
		s.wizardChoice = webdavWizardMerge
	}

	var detected string
	switch {
	case snap.remoteHasData && localCount > 0:
		detected = trf("检测到这是首次连接该网盘：这台电脑已有 %d 项内容，且网盘中也已有同步数据。", localCount)
	case snap.remoteHasData:
		detected = tr("检测到这是首次连接该网盘，且网盘中已有同步数据。")
	default:
		detected = trf("检测到这是首次连接该网盘，这台电脑当前已有 %d 项内容。", localCount)
	}

	ui.Column(c).
		Background(t.Surface).
		BorderWidth(1).
		BorderColor(t.Accent.Alpha(0.45)).
		Radius(10).
		Children(func() {
			a.settingsStackRow(c, tr("首次连接向导"), detected, func() {
				ui.Text(c, tr("首次连接前会自动备份本地文库（gotero.db），原备份文件会保留在数据目录中。请选择首次同步方式：")).
					FontSize(settingsRowDesc).
					TextColor(t.TextMuted)
				ui.RadioGroup(c, func() {
					ui.Column(c).Gap(6).Children(func() {
						ui.Radio(c.Key("webdav-wizard-merge"), &s.wizardChoice, webdavWizardMerge, tr("双向合并同步")).FontSize(settingsTextSize)
						ui.Text(c, tr("合并这台电脑与网盘中的条目、分类与文库内附件，双方数据都会保留（推荐）。")).FontSize(settingsRowDesc).TextColor(t.TextMuted)

						ui.Radio(c.Key("webdav-wizard-reset"), &s.wizardChoice, webdavWizardResetRemote, tr("以网盘为准还原")).FontSize(settingsTextSize)
						ui.Text(c, tr("用网盘中的内容替换这台电脑上的当前文库。")).FontSize(settingsRowDesc).TextColor(t.TextMuted)

						ui.Radio(c.Key("webdav-wizard-overwrite"), &s.wizardChoice, webdavWizardOverwriteRemote, tr("上传覆盖网盘")).FontSize(settingsTextSize)
						ui.Text(c, tr("以这台电脑上的当前文库为准上传并覆盖网盘内容。")).FontSize(settingsRowDesc).TextColor(t.TextMuted)
					})
				})
			})

			a.settingsRowSep(c)

			ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(9, 14).MinHeight(40).Children(func() {
				if !enabled {
					ui.Text(c, tr("请先开启下方「在这台电脑上同步」")).FontSize(settingsRowDesc).TextColor(t.TextMuted).Grow(1)
				} else {
					ui.Spacer(c)
				}
				if snap.wizardOpen {
					if ui.Button(c.Key("webdav-wizard-dismiss"), tr("稍后再说")).
						Disabled(snap.busy).
						Clicked() {
						s.mu.Lock()
						s.wizardOpen = false
						s.mu.Unlock()
					}
				}
				if ui.PrimaryButton(c.Key("webdav-wizard-confirm"), tr("开始首次同步")).
					Disabled(!enabled || snap.busy || normURL == "").
					Clicked() {
					a.webdavConfirmFirstSync()
				}
			})
		})
}

func (a *App) webdavConflictsCard(c *ui.Context, t *ui.Theme, snap webdavUISnapshot, uiState *webdavPaneUIState) {
	s := &a.webdavSync
	a.settingsCard(c, func() {
		if len(snap.conflicts) == 0 {
			a.settingsRow(c, tr("同步冲突记录"), tr("当前没有未处理的同步冲突。"), func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					if ui.Button(c.Key("webdav-conflicts-refresh"), tr("刷新记录")).Clicked() {
						a.webdavReloadConflicts()
					}
					if ui.Button(c.Key("webdav-conflicts-toggle"), tr("收起")).Clicked() {
						uiState.conflictsOpen = false
					}
				})
			})
			return
		}

		first := snap.conflicts[0]
		_, firstTitle := a.webdavConflictEntityLabel(first)
		firstField := webdavConflictFieldLabel(first.Field)
		bannerTitle := trf("有 %d 处改动要你看一下", len(snap.conflicts))
		bannerDesc := tr("多台设备同时修改了同一处内容，已保留较新的一版，未采用的值可查看或复制。")
		if len(snap.conflicts) == 1 && firstTitle != "" {
			bannerDesc = trf("两台电脑同时改了「%s」的%s，先保留了较新的一版。", firstTitle, firstField)
		}

		ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(11, 14).MinHeight(48).Children(func() {
			ui.Column(c).Gap(3).Grow(1).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
					ui.Icon(c, icons.Get("circle-alert")).FontSize(15).TextColor(t.Warning).Shrink(0)
					ui.Text(c, bannerTitle).FontSize(13.5).FontWeight(500)
				})
				ui.Text(c, bannerDesc).FontSize(settingsRowDesc).TextColor(t.TextMuted)
			})
			toggleLabel := tr("查看…")
			if uiState.conflictsOpen {
				toggleLabel = tr("收起")
			}
			if ui.Button(c.Key("webdav-conflicts-toggle"), toggleLabel).Clicked() {
				uiState.conflictsOpen = !uiState.conflictsOpen
			}
		})

		if !uiState.conflictsOpen {
			return
		}

		for _, cf := range snap.conflicts {
			cf := cf
			kindLabel, entityTitle := a.webdavConflictEntityLabel(cf)
			fieldLabel := webdavConflictFieldLabel(cf.Field)
			keptVal, lostVal, keptSide, lostSide := webdavConflictSideValues(cf)
			expanded := snap.expandedConflict == cf.ID

			a.settingsRowSep(c)

			ui.Column(c.Key(fmt.Sprintf("webdav-conflict-card-%d", cf.ID))).
				Gap(6).
				Padding(10, 14).
				Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, fmt.Sprintf("[%s] %s · %s", kindLabel, entityTitle, fieldLabel)).
							FontSize(13).
							FontWeight(500).
							Grow(1).
							SingleLine()

						toggleText := tr("查看详情")
						if expanded {
							toggleText = tr("收起详情")
						}
						if ui.Button(c.Key(fmt.Sprintf("webdav-conflict-detail-%d", cf.ID)), toggleText).Clicked() {
							s.mu.Lock()
							if s.expandedConflict == cf.ID {
								s.expandedConflict = 0
							} else {
								s.expandedConflict = cf.ID
							}
							s.mu.Unlock()
						}
						if ui.Button(c.Key(fmt.Sprintf("webdav-conflict-resolve-%d", cf.ID)), tr("标记已处理")).Clicked() {
							a.webdavResolveConflict(cf.ID)
						}
					})

					ui.Text(c, trf("未采用的值（%s）：%s", lostSide, lostVal)).
						FontSize(12).
						TextColor(t.Danger).
						Selectable()
					ui.Text(c, trf("当前保留的值（%s）：%s", keptSide, keptVal)).
						FontSize(12).
						TextColor(t.TextMuted).
						Selectable()

					if expanded {
						ui.Column(c).
							Gap(4).
							Padding(8, 10).
							Radius(6).
							Background(t.Background).
							BorderWidth(1).
							BorderColor(t.Border).
							Children(func() {
								if cf.CreatedAt != "" {
									ui.Text(c, tr("记录时间：")+cf.CreatedAt).FontSize(11.5).TextColor(t.TextMuted)
								}
								ui.Text(c, tr("条目标识：")+cf.EntityKey).FontSize(11.5).TextColor(t.TextMuted)
								ui.Text(c, tr("这台电脑当时内容：")+webdavCleanConflictValue(cf.LocalValue)).
									FontSize(11.5).
									Selectable()
								ui.Text(c, tr("网盘另一台设备内容：")+webdavCleanConflictValue(cf.RemoteValue)).
									FontSize(11.5).
									Selectable()
								if summary := webdavConflictPayloadSummary(cf); summary != "" {
									ui.Text(c, summary).FontSize(11).TextColor(t.TextMuted).Selectable()
								}
								ui.Row(c).Gap(8).Padding(4, 0, 0, 0).Children(func() {
									ui.Spacer(c)
									if ui.Button(c.Key(fmt.Sprintf("webdav-conflict-copy-%d", cf.ID)), tr("复制未采用的值")).Clicked() {
										c.WriteClipboard(lostVal)
										c.Toast(tr("已复制未采用的值"))
									}
								})
							})
					}
				})
		}

		a.settingsRowSep(c)
		ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(9, 14).Children(func() {
			ui.Spacer(c)
			if ui.Button(c.Key("webdav-conflicts-refresh"), tr("刷新记录")).Clicked() {
				a.webdavReloadConflicts()
			}
		})
	})
}

func (a *App) webdavServerCard(c *ui.Context, t *ui.Theme, enabled bool, normURL string, snap webdavUISnapshot, uiState *webdavPaneUIState) {
	s := &a.webdavSync
	hasConfigured := normURL != "" && a.webdavFirstSyncDone(normURL)

	a.settingsCap(c, tr("网盘"), nil)
	a.settingsCard(c, func() {
		if !uiState.editingServer && hasConfigured {
			desc := strings.TrimSpace(s.userInput)
			if desc == "" {
				desc = strings.TrimSpace(s.urlInput)
			}
			a.settingsRow(c, webdavProviderName(s.urlInput), desc, func() {
				if ui.Button(c.Key("webdav-server-edit"), tr("修改…")).Clicked() {
					uiState.editingServer = true
				}
			})
		} else {
			a.settingsStackRow(c, tr("网盘地址"), tr("坚果云示例：https://dav.jianguoyun.com/dav/Gotero/（同样支持 Nextcloud 等标准 WebDAV 网盘地址）"), func() {
				if ui.TextInput(c.Key("webdav-url"), &s.urlInput).
					FontSize(settingsTextSize).
					FillWidth().
					Placeholder("https://dav.jianguoyun.com/dav/Gotero/").
					Label(tr("输入网盘地址")).
					Changed() {
					_ = a.st.SetPref(prefWebDAVURL, strings.TrimSpace(s.urlInput))
					a.wakeWebDAVSyncScheduler()
				}
			})

			a.settingsRowSep(c)

			a.settingsStackRow(c, tr("用户名"), "", func() {
				if ui.TextInput(c.Key("webdav-username"), &s.userInput).
					FontSize(settingsTextSize).
					FillWidth().
					Placeholder(tr("网盘账号或邮箱")).
					Label(tr("输入用户名")).
					Changed() {
					_ = a.st.SetPref(prefWebDAVUsername, strings.TrimSpace(s.userInput))
				}
			})

			a.settingsRowSep(c)

			a.settingsStackRow(c, tr("应用密码"), tr("坚果云请填写在「账户信息 → 安全选项 → 第三方应用管理」中生成的应用密码。密码仅保存在这台电脑本地，不会写入日志。"), func() {
				if ui.TextInput(c.Key("webdav-password"), &s.passInput).
					FontSize(settingsTextSize).
					FillWidth().
					Password().
					Placeholder(tr("请在网盘安全设置中生成专用应用密码")).
					Label(tr("输入应用密码")).
					Changed() {
					_ = a.st.SetPref(prefWebDAVPassword, s.passInput)
				}
			})

			a.settingsRowSep(c)

			ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(9, 14).MinHeight(40).Children(func() {
				if uiState.editingServer && snap.verifyMsg != "" && snap.verifyKind == webdavMsgOK {
					ui.Text(c, snap.verifyMsg).
						FontSize(settingsRowDesc).
						TextColor(t.Success).
						Grow(1)
				} else {
					ui.Spacer(c)
				}
				if hasConfigured {
					if ui.Button(c.Key("webdav-server-done"), tr("完成")).Clicked() {
						uiState.editingServer = false
					}
				}
				if ui.Button(c.Key("webdav-verify"), tr("验证连接")).
					Disabled(snap.busy || strings.TrimSpace(s.urlInput) == "").
					Clicked() {
					a.webdavVerifyConnection()
				}
			})
		}

		a.settingsRowSep(c)

		if a.settingsSwitchRow(c, "webdav-enabled", tr("在这台电脑上同步"), "", &enabled) {
			a.setBoolPref(prefWebDAVEnabled, enabled)
			if enabled {
				norm := normalizeWebDAVURL(s.urlInput)
				if norm != "" && !a.webdavFirstSyncDone(norm) && (snap.remoteHasData || a.webdavLocalObjectCount() > 0) {
					s.mu.Lock()
					s.wizardOpen = true
					s.mu.Unlock()
				}
				a.wakeWebDAVSyncScheduler()
			}
		}
	})
}

func (a *App) webdavDangerCard(c *ui.Context, t *ui.Theme, enabled bool, snap webdavUISnapshot, uiState *webdavPaneUIState) {
	s := &a.webdavSync
	disabled := !enabled || snap.busy || strings.TrimSpace(s.urlInput) == ""

	a.settingsCard(c, func() {
		row := ui.Row(c.Key("webdav-danger-toggle")).
			AlignItems(ui.Center).
			Gap(12).
			Padding(9, 14).
			MinHeight(40).
			Cursor(ui.CursorPointer).
			Children(func() {
				a.settingsRowText(c, tr("恢复与强制覆盖"), tr("两台电脑内容对不上、又合不回来时才用"))
				chev := "chevron-right"
				if uiState.dangerOpen {
					chev = "chevron-down"
				}
				ui.Icon(c, icons.Get(chev)).FontSize(15).TextColor(t.TextMuted).Shrink(0)
			})
		if row.Clicked() {
			uiState.dangerOpen = !uiState.dangerOpen
		}

		if uiState.dangerOpen {
			a.settingsRowSep(c)
			a.settingsStackRow(c, tr("强制覆盖或还原"), tr("日常使用无需点击以下按钮。仅当多台设备内容出现严重分叉、需要强制以其中一端为准时使用；执行前都会自动备份本地文库（gotero.db）兜底。"), func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Spacer(c)
					if ui.Button(c.Key("webdav-reset-remote"), tr("还原成网盘版…")).
						TextColor(t.Danger).
						Disabled(disabled).
						Clicked() {
						s.askResetRemote = true
					}
					if ui.Button(c.Key("webdav-overwrite-remote"), tr("上传覆盖网盘…")).
						TextColor(t.Danger).
						Disabled(disabled).
						Clicked() {
						s.askOverwriteRemote = true
					}
				})
			})
		}
	})

	if s.askResetRemote {
		if ui.AlertDialog(c, &s.askResetRemote,
			tr("确认还原成网盘版？"),
			tr("这台电脑上的当前文库将被替换为网盘中的内容，本机尚未上传的修改不会保留。执行前会自动备份本地文库（gotero.db），如需找回可在数据目录中恢复备份。"),
			tr("取消"), tr("确认还原成网盘版")) == 1 {
			a.webdavRunResetToRemote()
		}
	}

	if s.askOverwriteRemote {
		if ui.AlertDialog(c, &s.askOverwriteRemote,
			tr("确认上传覆盖网盘？"),
			tr("网盘中的同步数据将以这台电脑上的当前文库为准重新覆盖，网盘上独有的条目将被标记删除。执行前会自动备份本地文库（gotero.db）作为兜底。"),
			tr("取消"), tr("确认上传覆盖网盘")) == 1 {
			a.webdavRunOverwriteRemote()
		}
	}
}

func webdavProviderName(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return tr("尚未设置网盘")
	}
	parsed, err := url.Parse(u)
	if err == nil && parsed.Host != "" {
		host := strings.ToLower(parsed.Host)
		if strings.Contains(host, "jianguoyun.com") {
			return tr("坚果云")
		}
		if strings.Contains(host, "nextcloud") || strings.Contains(strings.ToLower(parsed.Path), "nextcloud") {
			return "Nextcloud"
		}
		return parsed.Host
	}
	return tr("WebDAV 网盘")
}

func webdavMsgColor(t *ui.Theme, kind int) ui.Color {
	switch kind {
	case webdavMsgOK:
		return t.Success
	case webdavMsgWarn:
		return t.Warning
	case webdavMsgErr:
		return t.Danger
	default:
		return t.TextMuted
	}
}

func (a *App) webdavConflictEntityLabel(cf store.WebDAVConflict) (kindLabel, title string) {
	switch cf.EntityType {
	case sync.OpEntityCollection:
		kindLabel = tr("分类")
	case sync.OpEntityNote:
		kindLabel = tr("笔记")
	case sync.OpEntityAnnotation:
		kindLabel = tr("批注")
	case sync.OpEntityTag:
		kindLabel = tr("标签")
	case sync.OpEntityRelation:
		kindLabel = tr("关联")
	default:
		kindLabel = tr("条目")
	}

	title = webdavExtractTitleFromPayloads(cf.LocalPayload, cf.RemotePayload)
	if title == "" && a.st != nil && cf.EntityKey != "" {
		ctx := a.ctx()
		lib := a.webdavEnsureUserLibrary()
		if cf.EntityType == sync.OpEntityCollection {
			if obj, ok, err := a.st.GetObject(ctx, lib, sync.TypeCollection, cf.EntityKey); err == nil && ok && obj != nil {
				if n, _ := obj.Data["name"].(string); strings.TrimSpace(n) != "" {
					title = strings.TrimSpace(n)
				}
			}
		} else {
			if obj, ok, err := a.st.GetObject(ctx, lib, sync.TypeItem, cf.EntityKey); err == nil && ok && obj != nil {
				if t, _ := obj.Data["title"].(string); strings.TrimSpace(t) != "" {
					title = strings.TrimSpace(t)
				}
			}
		}
	}
	if title == "" {
		title = cf.EntityKey
	}
	return kindLabel, title
}

func webdavExtractTitleFromPayloads(payloads ...string) string {
	for _, raw := range payloads {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			continue
		}
		for _, k := range []string{"title", "name", "text", "comment", "note"} {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				clean := strings.TrimSpace(s)
				if len([]rune(clean)) > 40 {
					clean = string([]rune(clean)[:40]) + "…"
				}
				return clean
			}
		}
	}
	return ""
}

var webdavFieldNames = map[string]string{
	"":                 "整条记录",
	"title":            "标题",
	"abstractNote":     "摘要",
	"date":             "日期",
	"publicationTitle": "刊名",
	"publisher":        "出版社",
	"place":            "出版地",
	"volume":           "卷",
	"issue":            "期",
	"pages":            "页码",
	"DOI":              "DOI",
	"ISBN":             "ISBN",
	"ISSN":             "ISSN",
	"url":              "网址",
	"language":         "语言",
	"shortTitle":       "短标题",
	"extra":            "其他",
	"citationKey":      "引用键",
	"creators":         "作者",
	"tags":             "标签",
	"collections":      "所属分类",
	"relations":        "关联条目",
	"note":             "笔记内容",
	"text":             "批注文本",
	"comment":          "批注评论",
	"color":            "批注颜色",
	"name":             "分类名称",
	"parentCollection": "上级分类",
	"parentItem":       "上级条目",
}

func webdavConflictFieldLabel(field string) string {
	field = strings.TrimSpace(field)
	if zh, ok := webdavFieldNames[field]; ok {
		return tr(zh)
	}
	return field
}

func webdavCleanConflictValue(raw string) string {
	s := strings.TrimSpace(raw)
	switch s {
	case "":
		return tr("（空）")
	case "<deleted>", "deleted":
		return tr("已删除")
	case "present":
		return tr("保留条目")
	}
	var unquoted string
	if strings.HasPrefix(s, "\"") && json.Unmarshal([]byte(s), &unquoted) == nil {
		if strings.TrimSpace(unquoted) == "" {
			return tr("（空）")
		}
		return unquoted
	}
	return s
}

func webdavConflictSideValues(cf store.WebDAVConflict) (keptVal, lostVal, keptSide, lostSide string) {
	localClean := webdavCleanConflictValue(cf.LocalValue)
	remoteClean := webdavCleanConflictValue(cf.RemoteValue)
	if cf.Winner == "remote" {
		return remoteClean, localClean, tr("网盘较新内容"), tr("这台电脑原内容")
	}
	return localClean, remoteClean, tr("这台电脑较新内容"), tr("网盘另一台设备内容")
}

func webdavConflictPayloadSummary(cf store.WebDAVConflict) string {
	losingPayload := cf.LocalPayload
	if cf.Winner != "remote" {
		losingPayload = cf.RemotePayload
	}
	if strings.TrimSpace(losingPayload) == "" {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(losingPayload), &m); err != nil {
		return ""
	}
	var parts []string
	for _, key := range []string{"title", "name", "date", "publicationTitle", "DOI", "abstractNote", "comment"} {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			parts = append(parts, webdavConflictFieldLabel(key)+tr("：")+strings.TrimSpace(v))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return tr("未采用版本主要字段：") + strings.Join(parts, " ｜ ")
}
