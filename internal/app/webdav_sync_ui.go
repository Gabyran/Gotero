//go:build mygo_v0_pending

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
	snap := a.webdavSnapshotUI()
	enabled := a.webdavEnabled()

	root := ui.Column(c.Key("webdav-pane-root")).Gap(6)
	uiState := ui.Local(root, "webdav-pane-ui", func() webdavPaneUIState {
		return webdavPaneUIState{}
	})

	root.Children(func() {
		a.settingsHead(c, tr("同步"), tr("用坚果云、InfiniCLOUD、Nextcloud 等 WebDAV 网盘，或 R2、S3、MinIO 等对象存储，在几台电脑之间同步整个文库。"))

		a.webdavStatusCard(c, t, enabled, snap)

		targetKey := a.webdavTargetKey()
		localCount := a.webdavLocalObjectCount()
		showWizard := !a.webdavFirstSyncDone(targetKey) &&
			(snap.wizardOpen || (enabled && targetKey != "" && (snap.remoteHasData || localCount > 0)))
		if showWizard {
			a.webdavFirstSyncWizardCard(c, t, enabled, targetKey, localCount, snap)
		}

		if len(snap.conflicts) > 0 || uiState.conflictsOpen {
			a.webdavConflictsCard(c, t, snap, uiState)
		}

		a.webdavServerCard(c, t, enabled, targetKey, snap, uiState)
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
	hasTarget := a.webdavTargetKey() != ""

	var (
		dotColor  = t.TextMuted
		dotHollow = false
		title     string
		desc      string
		descColor = t.TextMuted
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
		if hasTarget {
			desc = tr("点右侧「立即同步」开始同步，或先验证网盘连接")
		} else if a.syncBackend() == syncBackendS3 {
			desc = tr("请先在下方填写存储桶（Bucket）与访问密钥")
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
				Disabled(!enabled || snap.busy || !hasTarget).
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
				if marginSelect(c.Key("webdav-interval"), &s.intervalLabel, labels).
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

func webdavProviderOptionLabels() []string {
	providers := sync.WebDAVProviders()
	out := make([]string, len(providers))
	for i, p := range providers {
		out[i] = tr(p.Name)
	}
	return out
}

func webdavProviderFromLabel(label string) sync.WebDAVProvider {
	for _, p := range sync.WebDAVProviders() {
		if p.Name == label || tr(p.Name) == label {
			return p
		}
	}
	p, _ := sync.WebDAVProviderByID(sync.WebDAVProviderCustom)
	return p
}

func (a *App) webdavCurrentProvider() sync.WebDAVProvider {
	s := &a.webdavSync
	if p, ok := sync.WebDAVProviderByID(s.providerID); ok {
		return p
	}
	if strings.TrimSpace(s.urlInput) != "" {
		return sync.DetectWebDAVProvider(s.urlInput)
	}
	p, _ := sync.WebDAVProviderByID(sync.WebDAVProviderJianguoyun)
	return p
}

func (a *App) webdavApplyProviderChoice(chosen sync.WebDAVProvider) {
	s := &a.webdavSync
	s.providerID = chosen.ID
	if a.st != nil {
		_ = a.st.SetPref(prefWebDAVProvider, string(chosen.ID))
	}

	curURL := strings.TrimSpace(s.urlInput)
	curDetected := sync.DetectWebDAVProvider(curURL)
	if chosen.DefaultURL != "" {
		if curURL == "" || curDetected.ID != chosen.ID {
			s.urlInput = chosen.DefaultURL
			if a.st != nil {
				_ = a.st.SetPref(prefWebDAVURL, s.urlInput)
			}
			a.wakeWebDAVSyncScheduler()
		}
		return
	}
	if sync.IsPresetDefaultWebDAVURL(curURL) ||
		(chosen.ID != sync.WebDAVProviderCustom && curURL != "" && curDetected.ID != sync.WebDAVProviderCustom && curDetected.ID != chosen.ID) {
		s.urlInput = ""
		if a.st != nil {
			_ = a.st.SetPref(prefWebDAVURL, "")
		}
		a.wakeWebDAVSyncScheduler()
	}
}

func s3ProviderOptionLabels() []string {
	providers := sync.S3Providers()
	out := make([]string, len(providers))
	for i, p := range providers {
		out[i] = tr(p.Name)
	}
	return out
}

func s3ProviderFromLabel(label string) sync.S3Provider {
	for _, p := range sync.S3Providers() {
		if p.Name == label || tr(p.Name) == label {
			return p
		}
	}
	p, _ := sync.S3ProviderByID(sync.S3ProviderCustom)
	return p
}

func (a *App) s3CurrentProvider() sync.S3Provider {
	s := &a.webdavSync
	if p, ok := sync.S3ProviderByID(s.s3ProviderID); ok {
		return p
	}
	if strings.TrimSpace(s.s3Endpoint) != "" {
		return sync.DetectS3Provider(s.s3Endpoint)
	}
	p, _ := sync.S3ProviderByID(sync.S3ProviderR2)
	return p
}

func (a *App) s3ApplyProviderChoice(chosen sync.S3Provider) {
	s := &a.webdavSync
	s.s3ProviderID = chosen.ID
	s.s3PathStyle = chosen.DefaultPathStyle
	if chosen.DefaultRegion != "" {
		s.s3Region = chosen.DefaultRegion
	} else {
		s.s3Region = ""
	}
	if chosen.ID == sync.S3ProviderAWS && strings.TrimSpace(s.s3Endpoint) != "" {
		if sync.DetectS3Provider(s.s3Endpoint).ID != sync.S3ProviderAWS {
			s.s3Endpoint = ""
		}
	}
	if a.st != nil {
		_ = a.st.SetPref(prefS3Provider, string(chosen.ID))
		_ = a.st.SetPref(prefS3Endpoint, strings.TrimSpace(s.s3Endpoint))
		_ = a.st.SetPref(prefS3Region, strings.TrimSpace(s.s3Region))
		_ = a.st.SetPref(prefS3PathStyle, boolPref(s.s3PathStyle))
	}
	a.wakeWebDAVSyncScheduler()
}

func s3ProviderDisplayName(endpoint string, providerID sync.S3ProviderID) string {
	if ep := strings.TrimSpace(endpoint); ep != "" {
		if det := sync.DetectS3Provider(ep); det.ID != sync.S3ProviderCustom {
			return tr(det.Name)
		}
	}
	if providerID != "" && providerID != sync.S3ProviderCustom {
		if p, ok := sync.S3ProviderByID(providerID); ok {
			return tr(p.Name)
		}
	}
	return tr("S3 对象存储")
}

func (a *App) webdavServerCard(c *ui.Context, t *ui.Theme, enabled bool, targetKey string, snap webdavUISnapshot, uiState *webdavPaneUIState) {
	s := &a.webdavSync
	backend := a.syncBackend()
	hasConfigured := targetKey != "" && a.webdavFirstSyncDone(targetKey)

	a.settingsCap(c, tr("网盘"), nil)
	a.settingsCard(c, func() {
		if !uiState.editingServer && hasConfigured {
			var title, desc string
			if backend == syncBackendS3 {
				title = s3ProviderDisplayName(s.s3Endpoint, s.s3ProviderID)
				bucket := strings.TrimSpace(s.s3Bucket)
				prefix := strings.Trim(strings.TrimSpace(s.s3Prefix), "/")
				if strings.HasPrefix(strings.ToLower(bucket), "s3://") {
					desc = bucket
				} else if prefix != "" {
					desc = "s3://" + bucket + "/" + prefix
				} else {
					desc = "s3://" + bucket
				}
			} else {
				title = webdavProviderName(s.urlInput, s.providerID)
				desc = strings.TrimSpace(s.userInput)
				if desc == "" {
					desc = strings.TrimSpace(s.urlInput)
				}
			}
			a.settingsRow(c, title, desc, func() {
				if ui.Button(c.Key("webdav-server-edit"), tr("修改…")).Clicked() {
					uiState.editingServer = true
				}
			})
		} else {
			backendWebDAVLabel := "WebDAV"
			backendS3Label := tr("S3 对象存储")
			backendLabel := backendWebDAVLabel
			if backend == syncBackendS3 {
				backendLabel = backendS3Label
			}
			a.settingsRow(c, tr("网盘服务"), "", func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					if marginSelect(c.Key("sync-backend"), &backendLabel, []string{backendWebDAVLabel, backendS3Label}).
						FontSize(settingsTextSize).
						Width(124).
						Label(tr("同步方式")).
						Changed() {
						newBackend := syncBackendWebDAV
						if backendLabel == backendS3Label {
							newBackend = syncBackendS3
						}
						s.mu.Lock()
						s.backend = newBackend
						s.verifyMsg = ""
						s.verifyKind = webdavMsgNone
						s.syncMsg = ""
						s.syncKind = webdavMsgNone
						s.mu.Unlock()
						_ = a.st.SetPref(prefSyncBackend, newBackend)
						backend = newBackend
						a.wakeWebDAVSyncScheduler()
					}

					if backend == syncBackendS3 {
						prov := a.s3CurrentProvider()
						provLabel := tr(prov.Name)
						if marginSelect(c.Key("s3-provider"), &provLabel, s3ProviderOptionLabels()).
							FontSize(settingsTextSize).
							Width(168).
							Label(tr("S3 服务")).
							Changed() {
							a.s3ApplyProviderChoice(s3ProviderFromLabel(provLabel))
						}
					} else {
						prov := a.webdavCurrentProvider()
						provLabel := tr(prov.Name)
						if marginSelect(c.Key("webdav-provider"), &provLabel, webdavProviderOptionLabels()).
							FontSize(settingsTextSize).
							Width(168).
							Label(tr("网盘服务")).
							Changed() {
							a.webdavApplyProviderChoice(webdavProviderFromLabel(provLabel))
						}
					}
				})
			})

			a.settingsRowSep(c)

			if backend == syncBackendS3 {
				a.webdavS3FormFields(c, s)
			} else {
				a.webdavDAVFormFields(c, s)
			}

			a.settingsRowSep(c)

			canVerify := strings.TrimSpace(s.urlInput) != ""
			if backend == syncBackendS3 {
				canVerify = strings.TrimSpace(s.s3Bucket) != ""
			}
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
					Disabled(snap.busy || !canVerify).
					Clicked() {
					a.webdavVerifyConnection()
				}
			})
		}

		a.settingsRowSep(c)

		if a.settingsSwitchRow(c, "webdav-enabled", tr("在这台电脑上同步"), "", &enabled) {
			a.setBoolPref(prefWebDAVEnabled, enabled)
			if enabled {
				tk := a.webdavTargetKey()
				if tk != "" && !a.webdavFirstSyncDone(tk) && (snap.remoteHasData || a.webdavLocalObjectCount() > 0) {
					s.mu.Lock()
					s.wizardOpen = true
					s.mu.Unlock()
				}
				a.wakeWebDAVSyncScheduler()
			}
		}
	})
}

func (a *App) webdavDAVFormFields(c *ui.Context, s *webdavSyncState) {
	prov := a.webdavCurrentProvider()

	urlHint := ""
	if prov.URLHint != "" {
		urlHint = tr(prov.URLHint)
	}
	urlPlaceholder := prov.URLPlaceholder
	if urlPlaceholder != "" {
		urlPlaceholder = tr(urlPlaceholder)
	}
	a.settingsStackRow(c, tr("网盘地址"), urlHint, func() {
		if ui.TextInput(c.Key("webdav-url"), &s.urlInput).
			FontSize(settingsTextSize).
			FillWidth().
			Placeholder(urlPlaceholder).
			Label(tr("输入网盘地址")).
			Changed() {
			trimmed := strings.TrimSpace(s.urlInput)
			_ = a.st.SetPref(prefWebDAVURL, trimmed)
			if det := sync.DetectWebDAVProvider(trimmed); det.ID != sync.WebDAVProviderCustom {
				s.providerID = det.ID
				_ = a.st.SetPref(prefWebDAVProvider, string(det.ID))
			}
			a.wakeWebDAVSyncScheduler()
		}
	})

	a.settingsRowSep(c)

	userPlaceholder := tr("网盘账号或邮箱")
	if prov.UsernamePlaceholder != "" {
		userPlaceholder = tr(prov.UsernamePlaceholder)
	}
	a.settingsStackRow(c, tr("用户名"), "", func() {
		if ui.TextInput(c.Key("webdav-username"), &s.userInput).
			FontSize(settingsTextSize).
			FillWidth().
			Placeholder(userPlaceholder).
			Label(tr("输入用户名")).
			Changed() {
			_ = a.st.SetPref(prefWebDAVUsername, strings.TrimSpace(s.userInput))
		}
	})

	a.settingsRowSep(c)

	passHint := tr("建议使用网盘生成的专用应用密码，只存在这台电脑上")
	if prov.PasswordHint != "" {
		passHint = tr(prov.PasswordHint)
	}
	a.settingsStackRow(c, tr("应用密码"), passHint, func() {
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
}

func (a *App) webdavS3FormFields(c *ui.Context, s *webdavSyncState) {
	prov := a.s3CurrentProvider()

	epHint := ""
	if prov.EndpointHint != "" {
		epHint = tr(prov.EndpointHint)
	}
	epPlaceholder := prov.EndpointPlaceholder
	if epPlaceholder != "" {
		epPlaceholder = tr(epPlaceholder)
	}
	a.settingsStackRow(c, tr("Endpoint 地址"), epHint, func() {
		if ui.TextInput(c.Key("s3-endpoint"), &s.s3Endpoint).
			FontSize(settingsTextSize).
			FillWidth().
			Placeholder(epPlaceholder).
			Label(tr("输入 S3 Endpoint")).
			Changed() {
			trimmed := strings.TrimSpace(s.s3Endpoint)
			_ = a.st.SetPref(prefS3Endpoint, trimmed)
			if trimmed != "" {
				det := sync.DetectS3Provider(trimmed)
				if det.ID != sync.S3ProviderCustom {
					s.s3ProviderID = det.ID
					_ = a.st.SetPref(prefS3Provider, string(det.ID))
					if strings.TrimSpace(s.s3Region) == "" {
						s.s3Region = sync.DefaultS3Region(trimmed)
						_ = a.st.SetPref(prefS3Region, s.s3Region)
					}
				}
			}
			a.wakeWebDAVSyncScheduler()
		}
	})

	a.settingsRowSep(c)

	a.settingsStackRow(c, tr("存储桶（Bucket）"), "", func() {
		if ui.TextInput(c.Key("s3-bucket"), &s.s3Bucket).
			FontSize(settingsTextSize).
			FillWidth().
			Placeholder(tr("例如 my-gotero-bucket")).
			Label(tr("输入存储桶名称")).
			Changed() {
			_ = a.st.SetPref(prefS3Bucket, strings.TrimSpace(s.s3Bucket))
			a.wakeWebDAVSyncScheduler()
		}
	})

	a.settingsRowSep(c)

	a.settingsStackRow(c, tr("目录前缀（可选）"), "", func() {
		if ui.TextInput(c.Key("s3-prefix"), &s.s3Prefix).
			FontSize(settingsTextSize).
			FillWidth().
			Placeholder(tr("例如 gotero（留空则存在存储桶根目录）")).
			Label(tr("输入目录前缀")).
			Changed() {
			_ = a.st.SetPref(prefS3Prefix, strings.TrimSpace(s.s3Prefix))
		}
	})

	a.settingsRowSep(c)

	regPlaceholder := prov.RegionPlaceholder
	if regPlaceholder == "" {
		regPlaceholder = "us-east-1"
	}
	a.settingsStackRow(c, tr("区域（Region）"), "", func() {
		if ui.TextInput(c.Key("s3-region"), &s.s3Region).
			FontSize(settingsTextSize).
			FillWidth().
			Placeholder(regPlaceholder).
			Label(tr("输入区域")).
			Changed() {
			_ = a.st.SetPref(prefS3Region, strings.TrimSpace(s.s3Region))
		}
	})

	a.settingsRowSep(c)

	a.settingsStackRow(c, "Access Key ID", "", func() {
		if ui.TextInput(c.Key("s3-access-key"), &s.s3AccessKey).
			FontSize(settingsTextSize).
			FillWidth().
			Placeholder(tr("输入 Access Key ID")).
			Label(tr("输入 Access Key ID")).
			Changed() {
			_ = a.st.SetPref(prefS3AccessKeyID, strings.TrimSpace(s.s3AccessKey))
		}
	})

	a.settingsRowSep(c)

	secretHint := tr("填写对象存储的 Access Key ID 与 Secret Access Key，密钥只存在这台电脑上")
	if prov.SecretHint != "" {
		secretHint = tr(prov.SecretHint)
	}
	a.settingsStackRow(c, "Secret Access Key", secretHint, func() {
		if ui.TextInput(c.Key("s3-secret-key"), &s.s3SecretKey).
			FontSize(settingsTextSize).
			FillWidth().
			Password().
			Placeholder(tr("输入 Secret Access Key")).
			Label(tr("输入 Secret Access Key")).
			Changed() {
			_ = a.st.SetPref(prefS3SecretAccessKey, s.s3SecretKey)
		}
	})

	a.settingsRowSep(c)

	pathStyle := s.s3PathStyle
	if a.settingsSwitchRow(c, "s3-path-style", tr("路径风格（Path-Style）"), tr("将存储桶名放在路径中（https://host/bucket/…），MinIO、R2 与自建服务建议开启"), &pathStyle) {
		s.s3PathStyle = pathStyle
		a.setBoolPref(prefS3PathStyle, pathStyle)
	}
}

func (a *App) webdavDangerCard(c *ui.Context, t *ui.Theme, enabled bool, snap webdavUISnapshot, uiState *webdavPaneUIState) {
	s := &a.webdavSync
	disabled := !enabled || snap.busy || a.webdavTargetKey() == ""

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
		if marginAlert(c, &s.askResetRemote,
			tr("确认还原成网盘版？"),
			tr("这台电脑上的当前文库将被替换为网盘中的内容，本机尚未上传的修改不会保留。执行前会自动备份本地文库（gotero.db），如需找回可在数据目录中恢复备份。"),
			tr("取消"), tr("确认还原成网盘版")) == 1 {
			a.webdavRunResetToRemote()
		}
	}

	if s.askOverwriteRemote {
		if marginAlert(c, &s.askOverwriteRemote,
			tr("确认上传覆盖网盘？"),
			tr("网盘中的同步数据将以这台电脑上的当前文库为准重新覆盖，网盘上独有的条目将被标记删除。执行前会自动备份本地文库（gotero.db）作为兜底。"),
			tr("取消"), tr("确认上传覆盖网盘")) == 1 {
			a.webdavRunOverwriteRemote()
		}
	}
}

func webdavProviderName(rawURL string, providerID sync.WebDAVProviderID) string {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return tr("尚未设置网盘")
	}
	if det := sync.DetectWebDAVProvider(u); det.ID != sync.WebDAVProviderCustom {
		return tr(det.Name)
	}
	if providerID != "" && providerID != sync.WebDAVProviderCustom {
		if prov, ok := sync.WebDAVProviderByID(providerID); ok {
			return tr(prov.Name)
		}
	}
	if parsed, err := url.Parse(u); err == nil && parsed.Host != "" {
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
