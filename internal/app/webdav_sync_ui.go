package app

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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

func (a *App) webdavSnapshotUI() webdavUISnapshot {
	st := &a.webdavSync
	st.mu.Lock()
	defer st.mu.Unlock()
	cp := make([]store.WebDAVConflict, len(st.conflicts))
	copy(cp, st.conflicts)
	return webdavUISnapshot{
		busy:             st.busy,
		phaseText:        st.phaseText,
		verifyMsg:        st.verifyMsg,
		verifyKind:       st.verifyKind,
		syncMsg:          st.syncMsg,
		syncKind:         st.syncKind,
		remoteHasData:    st.remoteHasData,
		wizardOpen:       st.wizardOpen,
		conflicts:        cp,
		expandedConflict: st.expandedConflict,
	}
}

func (a *App) webdavSettingsPane() {
	if a.st == nil {
		return
	}
	st := &a.webdavSync
	st.init()
	rev := st.sig()
	a.webdavLoadState()

	editingServer := ui.NewSignal(false)
	conflictsOpen := ui.NewSignal(false)
	dangerOpen := ui.NewSignal(false)
	enabledSig := ui.NewSignal(a.webdavEnabled())
	autoSig := ui.NewSignal(a.webdavAutoEnabled())
	intervalSig := ui.NewSignal(webdavIntervalOptionLabel(a.webdavIntervalSec()))

	ui.Watch(func() int { return rev.Get() + a.sig().prefsRev.Get() }, func(int, int) {
		enabledSig.Set(a.webdavEnabled())
		autoSig.Set(a.webdavAutoEnabled())
		intervalSig.Set(webdavIntervalOptionLabel(a.webdavIntervalSec()))
	})

	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
		a.settingsHead(tr("同步"), tr("用坚果云、InfiniCLOUD、Nextcloud 等 WebDAV 网盘，或 R2、S3、MinIO 等对象存储，在几台电脑之间同步整个文库。"))

		a.webdavStatusCard(enabledSig, autoSig, intervalSig)

		showWizard := func() bool {
			rev.Get()
			a.sig().prefsRev.Get()
			enabled := enabledSig.Get()
			snap := a.webdavSnapshotUI()
			targetKey := a.webdavTargetKey()
			localCount := a.webdavLocalObjectCount()
			return !a.webdavFirstSyncDone(targetKey) &&
				(snap.wizardOpen || (enabled && targetKey != "" && (snap.remoteHasData || localCount > 0)))
		}
		ui.Show(showWizard, func() {
			a.webdavFirstSyncWizardCard(enabledSig)
		})

		ui.Show(func() bool {
			rev.Get()
			return len(a.webdavSnapshotUI().conflicts) > 0 || conflictsOpen.Get()
		}, func() {
			a.webdavConflictsCard(conflictsOpen)
		})

		a.webdavServerCard(enabledSig, editingServer)
		for _, card := range []func(){
			func() { a.webdavAttachmentCacheCard(enabledSig) },
			func() { a.webdavDangerCard(enabledSig, dangerOpen) },
		} {
			ui.Column().Style(s.Width(s.Fill), s.Padding(spaceGroup, 0, 0, 0)).Children(card)
		}
	})
}

func (a *App) webdavStatusCard(enabledSig, autoSig *ui.Signal[bool], intervalSig *ui.Signal[string]) {
	st := &a.webdavSync
	rev := st.sig()

	statusInfo := func() (dotColor s.Color, dotHollow bool, title, desc string, descColor s.Color, hasTarget, busy bool) {
		rev.Get()
		a.sig().prefsRev.Get()
		enabled := enabledSig.Get()
		snap := a.webdavSnapshotUI()
		lastAt := strings.TrimSpace(a.st.Pref(prefWebDAVLastSyncAt, ""))
		lastSummary := strings.TrimSpace(a.st.Pref(prefWebDAVLastSummary, ""))
		if lastSummary == "" {
			lastSummary = tr("上传 0 · 下载 0 · 跳过 0 · 附件 0 个")
		}
		hasTarget = a.webdavTargetKey() != ""
		busy = snap.busy
		dotColor = s.Palette.TextMuted
		descColor = s.Palette.TextMuted

		switch {
		case snap.busy:
			dotColor = s.Palette.Accent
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
			dotColor = s.Palette.Danger
			title = tr("同步失败")
			desc = snap.syncMsg
			descColor = s.Palette.Danger
		case snap.verifyKind == webdavMsgErr && snap.verifyMsg != "":
			dotColor = s.Palette.Danger
			title = tr("连接失败")
			desc = snap.verifyMsg
			descColor = s.Palette.Danger
		case snap.syncKind == webdavMsgWarn && snap.syncMsg != "":
			dotColor = s.Palette.Warning
			title = tr("需要确认首次同步方式")
			desc = snap.syncMsg
			descColor = s.Palette.Warning
		case !enabled:
			dotHollow = true
			title = tr("同步未开启")
			if snap.verifyKind == webdavMsgOK && snap.verifyMsg != "" {
				dotColor = s.Palette.Success
				dotHollow = false
				desc = snap.verifyMsg
				descColor = s.Palette.Success
			} else if lastAt != "" {
				desc = lastAt + " · " + lastSummary
			} else {
				desc = tr("打开下方「在这台电脑上同步」后即可自动或手动同步")
			}
		case lastAt != "":
			dotColor = s.Palette.Success
			title = tr("已同步")
			desc = lastAt + " · " + lastSummary
			if snap.syncKind == webdavMsgOK && snap.syncMsg != "" && !strings.HasPrefix(snap.syncMsg, tr("同步完成")) {
				desc = snap.syncMsg
			}
		case snap.verifyKind == webdavMsgOK && snap.verifyMsg != "":
			dotColor = s.Palette.Success
			title = tr("连接成功")
			desc = snap.verifyMsg
			descColor = s.Palette.Success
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
		return
	}

	a.settingsCard(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(spacePair), s.Padding(spacePair, spaceInset), s.MinHeight(48)).Children(func() {
			ui.Column().Style(s.Gap(spaceTight), s.Grow(1)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
					ui.Box().Style(
						s.Width(7), s.Height(7), s.Radius(4), s.NoShrink(true),
						s.Dynamic(func() s.Attr {
							dotColor, dotHollow, _, _, _, _, _ := statusInfo()
							if dotHollow {
								return s.Of(s.BorderWidth(1.5), s.BorderColor(dotColor))
							}
							return s.Background(dotColor)
						}),
					)
					ui.Text(func() string { _, _, title, _, _, _, _ := statusInfo(); return title }).
						Style(s.FontSize(13.5), s.FontWeight(500))
				})
				ui.Show(func() bool { _, _, _, desc, _, _, _ := statusInfo(); return desc != "" }, func() {
					ui.Text(func() string { _, _, _, desc, _, _, _ := statusInfo(); return desc }).
						Style(s.FontSize(settingsRowDesc), s.TextColor(func() s.Color { _, _, _, _, col, _, _ := statusInfo(); return col }))
				})
			})

			ui.PrimaryButton("").Label(tr("立即同步")).Disabled(func() bool {
				_, _, _, _, _, hasTarget, busy := statusInfo()
				return !enabledSig.Get() || busy || !hasTarget
			}).OnClick(a.webdavSyncNow).Children(func() {
				ui.Icon(icons.Get("refresh-cw")).Style(s.FontSize(13))
				ui.Text(tr("立即同步")).Style(s.SingleLine(true))
			})
		})

		a.settingsRowSep()

		ui.Row().Style(s.Align(s.Center), s.Gap(spacePair), s.Padding(spaceGroup, spaceInset), s.MinHeight(40)).Children(func() {
			a.settingsRowText(tr("自动同步"), tr("在后台定时同步，不用手动点")).
				Style(s.Dynamic(func() s.Attr {
					if enabledSig.Get() {
						return s.Cursor(s.CursorPointer)
					}
					return s.Attr{}
				})).OnClick(func() {
				if !enabledSig.Peek() {
					return
				}
				next := !autoSig.Peek()
				autoSig.Set(next)
				_ = a.st.SetPref(prefWebDAVAuto, strconv.FormatBool(next))
				a.wakeWebDAVSyncScheduler()
			})

			ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
				labels := webdavIntervalOptionLabels()
				marginSelect(intervalSig, labels).
					Style(s.FontSize(settingsTextSize), s.Width(132)).
					Label(tr("定时同步间隔")).
					Disabled(func() bool { return !enabledSig.Get() || !autoSig.Get() }).
					OnChange(func() {
						chosen := intervalSig.Peek()
						st.intervalLabel = chosen
						sec := webdavIntervalSecFromLabel(chosen)
						_ = a.st.SetPref(prefWebDAVIntervalSec, strconv.Itoa(sec))
						a.wakeWebDAVSyncScheduler()
					})

				ui.Switch(autoSig, "").
					Label(tr("自动同步")).
					Disabled(func() bool { return !enabledSig.Get() }).
					OnChange(func() {
						_ = a.st.SetPref(prefWebDAVAuto, strconv.FormatBool(autoSig.Peek()))
						a.wakeWebDAVSyncScheduler()
					})
			})
		})
	})
}

func (a *App) webdavFirstSyncWizardCard(enabledSig *ui.Signal[bool]) {
	st := &a.webdavSync
	rev := st.sig()
	if st.wizardChoice == "" {
		st.wizardChoice = webdavWizardMerge
	}
	choiceSig := ui.NewSignal(st.wizardChoice)

	detected := func() string {
		rev.Get()
		snap := a.webdavSnapshotUI()
		localCount := a.webdavLocalObjectCount()
		switch {
		case snap.remoteHasData && localCount > 0:
			return trf("检测到这是首次连接该网盘：这台电脑已有 %d 项内容，且网盘中也已有同步数据。", localCount)
		case snap.remoteHasData:
			return tr("检测到这是首次连接该网盘，且网盘中已有同步数据。")
		default:
			return trf("检测到这是首次连接该网盘，这台电脑当前已有 %d 项内容。", localCount)
		}
	}

	ui.Column().Style(
		s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.45)),
		s.Radius(10),
	).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset)).Children(func() {
			ui.Column().Style(s.Gap(spaceTight)).Children(func() {
				ui.Text(tr("首次连接向导")).Style(s.FontSize(settingsRowLabel), s.LineHeight(1.23))
				ui.Text(detected).Style(settingsDescStyle)
			})
			ui.Text(tr("首次连接前会自动备份本地文库（gotero.db），原备份文件会保留在数据目录中。请选择首次同步方式：")).
				Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted))
			ui.RadioGroup(func() {
				ui.Column().Style(s.Gap(spaceGroup)).Children(func() {
					ui.Radio(choiceSig, webdavWizardMerge, tr("双向合并同步")).Style(s.FontSize(settingsTextSize)).OnChange(func() {
						st.mu.Lock()
						st.wizardChoice = choiceSig.Peek()
						st.mu.Unlock()
					})
					ui.Text(tr("合并这台电脑与网盘中的条目、分类与文库内附件，双方数据都会保留（推荐）。")).
						Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted))

					ui.Radio(choiceSig, webdavWizardResetRemote, tr("以网盘为准还原")).Style(s.FontSize(settingsTextSize)).OnChange(func() {
						st.mu.Lock()
						st.wizardChoice = choiceSig.Peek()
						st.mu.Unlock()
					})
					ui.Text(tr("用网盘中的内容替换这台电脑上的当前文库。")).
						Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted))

					ui.Radio(choiceSig, webdavWizardOverwriteRemote, tr("上传覆盖网盘")).Style(s.FontSize(settingsTextSize)).OnChange(func() {
						st.mu.Lock()
						st.wizardChoice = choiceSig.Peek()
						st.mu.Unlock()
					})
					ui.Text(tr("以这台电脑上的当前文库为准上传并覆盖网盘内容。")).
						Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted))
				})
			})
		})

		a.settingsRowSep()

		ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset), s.MinHeight(40)).Children(func() {
			ui.Show(func() bool { return !enabledSig.Get() }, func() {
				ui.Text(tr("请先开启下方「在这台电脑上同步」")).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			}, func() {
				ui.Spacer()
			})
			ui.Show(func() bool { rev.Get(); return a.webdavSnapshotUI().wizardOpen }, func() {
				ui.Button(tr("稍后再说")).Disabled(func() bool { rev.Get(); return a.webdavSnapshotUI().busy }).OnClick(func() {
					st.mu.Lock()
					st.wizardOpen = false
					st.mu.Unlock()
					bumpRev(rev)
				})
			})
			ui.PrimaryButton(tr("开始首次同步")).Disabled(func() bool {
				rev.Get()
				return !enabledSig.Get() || a.webdavSnapshotUI().busy || a.webdavTargetKey() == ""
			}).OnClick(a.webdavConfirmFirstSync)
		})
	})
}

func (a *App) webdavConflictsCard(conflictsOpen *ui.Signal[bool]) {
	c := ui.Current()
	st := &a.webdavSync
	rev := st.sig()

	a.settingsCard(func() {
		ui.Dynamic(func() {
			rev.Get()
			snap := a.webdavSnapshotUI()
			if len(snap.conflicts) == 0 {
				a.settingsRow(tr("同步冲突记录"), tr("当前没有未处理的同步冲突。"), func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
						ui.Button(tr("刷新记录")).OnClick(func() {
							a.webdavReloadConflicts()
							bumpRev(rev)
						})
						ui.Button(tr("收起")).OnClick(func() {
							conflictsOpen.Set(false)
						})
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

			ui.Row().Style(s.Align(s.Center), s.Gap(spacePair), s.Padding(spacePair, spaceInset), s.MinHeight(48)).Children(func() {
				ui.Column().Style(s.Gap(spaceTight), s.Grow(1)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
						ui.Icon(icons.Get("circle-alert")).Style(s.FontSize(15), s.TextColor(s.Palette.Warning), s.NoShrink(true))
						ui.Text(bannerTitle).Style(s.FontSize(13.5), s.FontWeight(500))
					})
					ui.Text(bannerDesc).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted))
				})
				ui.Button(func() string {
					if conflictsOpen.Get() {
						return tr("收起")
					}
					return tr("查看…")
				}).OnClick(func() {
					conflictsOpen.Set(!conflictsOpen.Peek())
				})
			})

			if !conflictsOpen.Get() {
				return
			}

			for _, cf := range snap.conflicts {
				cf := cf
				kindLabel, entityTitle := a.webdavConflictEntityLabel(cf)
				fieldLabel := webdavConflictFieldLabel(cf.Field)
				keptVal, lostVal, keptSide, lostSide := webdavConflictSideValues(cf)
				expanded := snap.expandedConflict == cf.ID

				a.settingsRowSep()

				ui.Column().Style(s.Gap(spaceGroup), s.Padding(spacePair, spaceInset)).Children(func() {
					ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
						ui.Text(fmt.Sprintf("[%s] %s · %s", kindLabel, entityTitle, fieldLabel)).
							Style(s.FontSize(13), s.FontWeight(500), s.Grow(1), s.SingleLine(true))

						toggleText := tr("查看详情")
						if expanded {
							toggleText = tr("收起详情")
						}
						ui.Button(toggleText).OnClick(func() {
							st.mu.Lock()
							if st.expandedConflict == cf.ID {
								st.expandedConflict = 0
							} else {
								st.expandedConflict = cf.ID
							}
							st.mu.Unlock()
							bumpRev(rev)
						})
						ui.Button(tr("标记已处理")).OnClick(func() {
							a.webdavResolveConflict(cf.ID)
						})
					})

					ui.Text(trf("未采用的值（%s）：%s", lostSide, lostVal)).
						Style(s.FontSize(12), s.TextColor(s.Palette.Danger)).Selectable()
					ui.Text(trf("当前保留的值（%s）：%s", keptSide, keptVal)).
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Selectable()

					if expanded {
						ui.Column().Style(
							s.Gap(spaceTight), s.Padding(spaceGroup, spacePair), s.Radius(6),
							s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
						).Children(func() {
							if cf.CreatedAt != "" {
								ui.Text(tr("记录时间：")+cf.CreatedAt).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
							}
							ui.Text(tr("条目标识：")+cf.EntityKey).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
							ui.Text(tr("这台电脑当时内容：") + webdavCleanConflictValue(cf.LocalValue)).
								Style(s.FontSize(11.5)).Selectable()
							ui.Text(tr("网盘另一台设备内容：") + webdavCleanConflictValue(cf.RemoteValue)).
								Style(s.FontSize(11.5)).Selectable()
							if summary := webdavConflictPayloadSummary(cf); summary != "" {
								ui.Text(summary).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted)).Selectable()
							}
							ui.Row().Style(s.Gap(spaceGroup), s.Padding(spaceTight, 0, 0, 0)).Children(func() {
								ui.Spacer()
								ui.Button(tr("复制未采用的值")).OnClick(func() {
									c.WriteClipboard(lostVal)
									c.Toast(tr("已复制未采用的值"))
								})
							})
						})
					}
				})
			}

			a.settingsRowSep()
			ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset)).Children(func() {
				ui.Spacer()
				ui.Button(tr("刷新记录")).OnClick(func() {
					a.webdavReloadConflicts()
					bumpRev(rev)
				})
			})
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
	st := &a.webdavSync
	if p, ok := sync.WebDAVProviderByID(st.providerID); ok {
		return p
	}
	if strings.TrimSpace(st.urlInput) != "" {
		return sync.DetectWebDAVProvider(st.urlInput)
	}
	p, _ := sync.WebDAVProviderByID(sync.WebDAVProviderJianguoyun)
	return p
}

func (a *App) webdavApplyProviderChoice(chosen sync.WebDAVProvider) {
	st := &a.webdavSync
	st.providerID = chosen.ID
	if a.st != nil {
		_ = a.st.SetPref(prefWebDAVProvider, string(chosen.ID))
	}

	curURL := strings.TrimSpace(st.urlInput)
	curDetected := sync.DetectWebDAVProvider(curURL)
	if chosen.DefaultURL != "" {
		if curURL == "" || curDetected.ID != chosen.ID {
			st.urlInput = chosen.DefaultURL
			if a.st != nil {
				_ = a.st.SetPref(prefWebDAVURL, st.urlInput)
			}
			a.wakeWebDAVSyncScheduler()
		}
		bumpRev(st.sig())
		return
	}
	if sync.IsPresetDefaultWebDAVURL(curURL) ||
		(chosen.ID != sync.WebDAVProviderCustom && curURL != "" && curDetected.ID != sync.WebDAVProviderCustom && curDetected.ID != chosen.ID) {
		st.urlInput = ""
		if a.st != nil {
			_ = a.st.SetPref(prefWebDAVURL, "")
		}
		a.wakeWebDAVSyncScheduler()
	}
	bumpRev(st.sig())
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
	st := &a.webdavSync
	if p, ok := sync.S3ProviderByID(st.s3ProviderID); ok {
		return p
	}
	if strings.TrimSpace(st.s3Endpoint) != "" {
		return sync.DetectS3Provider(st.s3Endpoint)
	}
	p, _ := sync.S3ProviderByID(sync.S3ProviderR2)
	return p
}

func (a *App) s3ApplyProviderChoice(chosen sync.S3Provider) {
	st := &a.webdavSync
	st.s3ProviderID = chosen.ID
	st.s3PathStyle = chosen.DefaultPathStyle
	if chosen.DefaultRegion != "" {
		st.s3Region = chosen.DefaultRegion
	} else {
		st.s3Region = ""
	}
	if chosen.ID == sync.S3ProviderAWS && strings.TrimSpace(st.s3Endpoint) != "" {
		if sync.DetectS3Provider(st.s3Endpoint).ID != sync.S3ProviderAWS {
			st.s3Endpoint = ""
		}
	}
	if a.st != nil {
		_ = a.st.SetPref(prefS3Provider, string(chosen.ID))
		_ = a.st.SetPref(prefS3Endpoint, strings.TrimSpace(st.s3Endpoint))
		_ = a.st.SetPref(prefS3Region, strings.TrimSpace(st.s3Region))
		_ = a.st.SetPref(prefS3PathStyle, strconv.FormatBool(st.s3PathStyle))
	}
	a.wakeWebDAVSyncScheduler()
	bumpRev(st.sig())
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

func (a *App) webdavServerCard(enabledSig, editingServer *ui.Signal[bool]) {
	st := &a.webdavSync
	rev := st.sig()

	hasConfigured := func() bool {
		rev.Get()
		targetKey := a.webdavTargetKey()
		return targetKey != "" && a.webdavFirstSyncDone(targetKey)
	}

	a.settingsCap(tr("网盘"), nil)
	a.settingsCard(func() {
		ui.Show(func() bool { return !editingServer.Get() && hasConfigured() }, func() {
			summary := func() (string, string) {
				rev.Get()
				if a.syncBackend() == syncBackendS3 {
					title := s3ProviderDisplayName(st.s3Endpoint, st.s3ProviderID)
					bucket := strings.TrimSpace(st.s3Bucket)
					prefix := strings.Trim(strings.TrimSpace(st.s3Prefix), "/")
					desc := "s3://" + bucket
					if strings.HasPrefix(strings.ToLower(bucket), "s3://") {
						desc = bucket
					} else if prefix != "" {
						desc = "s3://" + bucket + "/" + prefix
					}
					return title, desc
				}
				title := webdavProviderName(st.urlInput, st.providerID)
				desc := strings.TrimSpace(st.userInput)
				if desc == "" {
					desc = strings.TrimSpace(st.urlInput)
				}
				return title, desc
			}
			ui.Row().Style(settingsRowStyle).Children(func() {
				ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
					ui.Text(func() string { t, _ := summary(); return t }).Style(s.FontSize(settingsRowLabel), s.LineHeight(1.23))
					ui.Text(func() string { _, d := summary(); return d }).Style(settingsDescStyle)
				})
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Button(tr("修改…")).OnClick(func() {
						editingServer.Set(true)
					})
				})
			})
		}, func() {
			backendWebDAVLabel := "WebDAV"
			backendS3Label := tr("S3 对象存储")
			backendInit := backendWebDAVLabel
			if a.syncBackend() == syncBackendS3 {
				backendInit = backendS3Label
			}
			backendSig := ui.NewSignal(backendInit)
			s3ProvSig := ui.NewSignal(tr(a.s3CurrentProvider().Name))
			davProvSig := ui.NewSignal(tr(a.webdavCurrentProvider().Name))

			ui.Watch(func() int { return rev.Get() + a.sig().prefsRev.Get() }, func(int, int) {
				if a.syncBackend() == syncBackendS3 {
					backendSig.Set(backendS3Label)
				} else {
					backendSig.Set(backendWebDAVLabel)
				}
				s3ProvSig.Set(tr(a.s3CurrentProvider().Name))
				davProvSig.Set(tr(a.webdavCurrentProvider().Name))
			})

			a.settingsRow(tr("网盘服务"), "", func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
					marginSelect(backendSig, []string{backendWebDAVLabel, backendS3Label}).
						Style(s.FontSize(settingsTextSize), s.Width(124)).
						Label(tr("同步方式")).
						OnChange(func() {
							newBackend := syncBackendWebDAV
							if backendSig.Peek() == backendS3Label {
								newBackend = syncBackendS3
							}
							st.mu.Lock()
							st.backend = newBackend
							st.verifyMsg = ""
							st.verifyKind = webdavMsgNone
							st.syncMsg = ""
							st.syncKind = webdavMsgNone
							st.mu.Unlock()
							_ = a.st.SetPref(prefSyncBackend, newBackend)
							a.wakeWebDAVSyncScheduler()
							bumpRev(rev)
						})

					ui.Show(func() bool { rev.Get(); return a.syncBackend() == syncBackendS3 }, func() {
						marginSelect(s3ProvSig, s3ProviderOptionLabels()).
							Style(s.FontSize(settingsTextSize), s.Width(168)).
							Label(tr("S3 服务")).
							OnChange(func() {
								a.s3ApplyProviderChoice(s3ProviderFromLabel(s3ProvSig.Peek()))
							})
					}, func() {
						marginSelect(davProvSig, webdavProviderOptionLabels()).
							Style(s.FontSize(settingsTextSize), s.Width(168)).
							Label(tr("网盘服务")).
							OnChange(func() {
								a.webdavApplyProviderChoice(webdavProviderFromLabel(davProvSig.Peek()))
							})
					})
				})
			})

			a.settingsRowSep()

			ui.Show(func() bool { rev.Get(); return a.syncBackend() == syncBackendS3 }, func() {
				a.webdavS3FormFields()
			}, func() {
				a.webdavDAVFormFields()
			})

			a.settingsRowSep()

			ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset), s.MinHeight(40)).Children(func() {
				ui.Show(func() bool {
					rev.Get()
					snap := a.webdavSnapshotUI()
					return editingServer.Get() && snap.verifyMsg != "" && snap.verifyKind == webdavMsgOK
				}, func() {
					ui.Text(func() string {
						rev.Get()
						return a.webdavSnapshotUI().verifyMsg
					}).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.Success), s.Grow(1))
				}, func() {
					ui.Spacer()
				})
				ui.Show(hasConfigured, func() {
					ui.Button(tr("完成")).OnClick(func() {
						editingServer.Set(false)
					})
				})
				ui.Button(tr("验证连接")).
					Disabled(func() bool {
						rev.Get()
						snap := a.webdavSnapshotUI()
						canVerify := strings.TrimSpace(st.urlInput) != ""
						if a.syncBackend() == syncBackendS3 {
							canVerify = strings.TrimSpace(st.s3Bucket) != ""
						}
						return snap.busy || !canVerify
					}).
					OnClick(a.webdavVerifyConnection)
			})
		})

		a.settingsRowSep()

		a.settingsSwitchRow(tr("在这台电脑上同步"), "", enabledSig, func(enabled bool) {
			if a.st != nil {
				_ = a.st.SetPref(prefWebDAVEnabled, strconv.FormatBool(enabled))
			}
			if enabled {
				snap := a.webdavSnapshotUI()
				tk := a.webdavTargetKey()
				if tk != "" && !a.webdavFirstSyncDone(tk) && (snap.remoteHasData || a.webdavLocalObjectCount() > 0) {
					st.mu.Lock()
					st.wizardOpen = true
					st.mu.Unlock()
					bumpRev(rev)
				}
				a.wakeWebDAVSyncScheduler()
			}
		})
	})
}

func (a *App) webdavDAVFormFields() {
	st := &a.webdavSync
	rev := st.sig()
	urlSig := ui.NewSignal(st.urlInput)
	userSig := ui.NewSignal(st.userInput)
	passSig := ui.NewSignal(st.passInput)

	ui.Watch(func() int { return rev.Get() }, func(int, int) {
		if urlSig.Peek() != st.urlInput {
			urlSig.Set(st.urlInput)
		}
		if userSig.Peek() != st.userInput {
			userSig.Set(st.userInput)
		}
		if passSig.Peek() != st.passInput {
			passSig.Set(st.passInput)
		}
	})

	ui.DynamicOn(func() sync.WebDAVProviderID {
		rev.Get()
		return a.webdavCurrentProvider().ID
	}, func(_ sync.WebDAVProviderID) {
		prov := a.webdavCurrentProvider()
		urlHint := ""
		if prov.URLHint != "" {
			urlHint = tr(prov.URLHint)
		}
		urlPlaceholder := prov.URLPlaceholder
		if urlPlaceholder != "" {
			urlPlaceholder = tr(urlPlaceholder)
		}
		a.settingsStackRow(tr("网盘地址"), urlHint, func() {
			ui.TextInput(urlSig).
				Placeholder(urlPlaceholder).
				OnChange(func() {
					st.urlInput = urlSig.Peek()
					trimmed := strings.TrimSpace(st.urlInput)
					_ = a.st.SetPref(prefWebDAVURL, trimmed)
					if det := sync.DetectWebDAVProvider(trimmed); det.ID != sync.WebDAVProviderCustom && det.ID != st.providerID {
						st.providerID = det.ID
						_ = a.st.SetPref(prefWebDAVProvider, string(det.ID))
						bumpRev(rev)
					} else if trimmed == "" || len(trimmed) <= 1 {
						bumpRev(rev)
					}
					a.wakeWebDAVSyncScheduler()
				}).
				Style(s.FontSize(settingsTextSize), s.Width(s.Fill)).
				Label(tr("输入网盘地址"))
		})

		a.settingsRowSep()

		userPlaceholder := tr("网盘账号或邮箱")
		if prov.UsernamePlaceholder != "" {
			userPlaceholder = tr(prov.UsernamePlaceholder)
		}
		a.settingsStackRow(tr("用户名"), "", func() {
			ui.TextInput(userSig).
				Placeholder(userPlaceholder).
				OnChange(func() {
					st.userInput = userSig.Peek()
					_ = a.st.SetPref(prefWebDAVUsername, strings.TrimSpace(st.userInput))
				}).
				Style(s.FontSize(settingsTextSize), s.Width(s.Fill)).
				Label(tr("输入用户名"))
		})

		a.settingsRowSep()

		passHint := tr("建议使用网盘生成的专用应用密码，只存在这台电脑上")
		if prov.PasswordHint != "" {
			passHint = tr(prov.PasswordHint)
		}
		a.settingsStackRow(tr("应用密码"), passHint, func() {
			ui.TextInput(passSig).
				Password(true).
				Placeholder(tr("请在网盘安全设置中生成专用应用密码")).
				OnChange(func() {
					st.passInput = passSig.Peek()
					_ = a.st.SetPref(prefWebDAVPassword, st.passInput)
				}).
				Style(s.FontSize(settingsTextSize), s.Width(s.Fill)).
				Label(tr("输入应用密码"))
		})
	})
}

func (a *App) webdavS3FormFields() {
	st := &a.webdavSync
	rev := st.sig()
	epSig := ui.NewSignal(st.s3Endpoint)
	bucketSig := ui.NewSignal(st.s3Bucket)
	prefixSig := ui.NewSignal(st.s3Prefix)
	regionSig := ui.NewSignal(st.s3Region)
	akSig := ui.NewSignal(st.s3AccessKey)
	skSig := ui.NewSignal(st.s3SecretKey)
	psSig := ui.NewSignal(st.s3PathStyle)

	ui.Watch(func() int { return rev.Get() }, func(int, int) {
		if epSig.Peek() != st.s3Endpoint {
			epSig.Set(st.s3Endpoint)
		}
		if bucketSig.Peek() != st.s3Bucket {
			bucketSig.Set(st.s3Bucket)
		}
		if prefixSig.Peek() != st.s3Prefix {
			prefixSig.Set(st.s3Prefix)
		}
		if regionSig.Peek() != st.s3Region {
			regionSig.Set(st.s3Region)
		}
		if akSig.Peek() != st.s3AccessKey {
			akSig.Set(st.s3AccessKey)
		}
		if skSig.Peek() != st.s3SecretKey {
			skSig.Set(st.s3SecretKey)
		}
		if psSig.Peek() != st.s3PathStyle {
			psSig.Set(st.s3PathStyle)
		}
	})

	ui.DynamicOn(func() sync.S3ProviderID {
		rev.Get()
		return a.s3CurrentProvider().ID
	}, func(_ sync.S3ProviderID) {
		prov := a.s3CurrentProvider()
		epHint := ""
		if prov.EndpointHint != "" {
			epHint = tr(prov.EndpointHint)
		}
		epPlaceholder := prov.EndpointPlaceholder
		if epPlaceholder != "" {
			epPlaceholder = tr(epPlaceholder)
		}
		a.settingsStackRow(tr("Endpoint 地址"), epHint, func() {
			ui.TextInput(epSig).
				Placeholder(epPlaceholder).
				OnChange(func() {
					st.s3Endpoint = epSig.Peek()
					trimmed := strings.TrimSpace(st.s3Endpoint)
					_ = a.st.SetPref(prefS3Endpoint, trimmed)
					if trimmed != "" {
						det := sync.DetectS3Provider(trimmed)
						if det.ID != sync.S3ProviderCustom && det.ID != st.s3ProviderID {
							st.s3ProviderID = det.ID
							_ = a.st.SetPref(prefS3Provider, string(det.ID))
							if strings.TrimSpace(st.s3Region) == "" {
								st.s3Region = sync.DefaultS3Region(trimmed)
								_ = a.st.SetPref(prefS3Region, st.s3Region)
							}
							bumpRev(rev)
						}
					}
					a.wakeWebDAVSyncScheduler()
				}).
				Style(s.FontSize(settingsTextSize), s.Width(s.Fill)).
				Label(tr("输入 S3 Endpoint"))
		})

		a.settingsRowSep()

		a.settingsStackRow(tr("存储桶（Bucket）"), "", func() {
			ui.TextInput(bucketSig).
				Placeholder(tr("例如 my-gotero-bucket")).
				OnChange(func() {
					wasEmpty := strings.TrimSpace(st.s3Bucket) == ""
					st.s3Bucket = bucketSig.Peek()
					_ = a.st.SetPref(prefS3Bucket, strings.TrimSpace(st.s3Bucket))
					if wasEmpty != (strings.TrimSpace(st.s3Bucket) == "") {
						bumpRev(rev)
					}
					a.wakeWebDAVSyncScheduler()
				}).
				Style(s.FontSize(settingsTextSize), s.Width(s.Fill)).
				Label(tr("输入存储桶名称"))
		})

		a.settingsRowSep()

		a.settingsStackRow(tr("目录前缀（可选）"), "", func() {
			ui.TextInput(prefixSig).
				Placeholder(tr("例如 gotero（留空则存在存储桶根目录）")).
				OnChange(func() {
					st.s3Prefix = prefixSig.Peek()
					_ = a.st.SetPref(prefS3Prefix, strings.TrimSpace(st.s3Prefix))
				}).
				Style(s.FontSize(settingsTextSize), s.Width(s.Fill)).
				Label(tr("输入目录前缀"))
		})

		a.settingsRowSep()

		regPlaceholder := prov.RegionPlaceholder
		if regPlaceholder == "" {
			regPlaceholder = "us-east-1"
		}
		a.settingsStackRow(tr("区域（Region）"), "", func() {
			ui.TextInput(regionSig).
				Placeholder(regPlaceholder).
				OnChange(func() {
					st.s3Region = regionSig.Peek()
					_ = a.st.SetPref(prefS3Region, strings.TrimSpace(st.s3Region))
				}).
				Style(s.FontSize(settingsTextSize), s.Width(s.Fill)).
				Label(tr("输入区域"))
		})

		a.settingsRowSep()

		a.settingsStackRow("Access Key ID", "", func() {
			ui.TextInput(akSig).
				Placeholder(tr("输入 Access Key ID")).
				OnChange(func() {
					st.s3AccessKey = akSig.Peek()
					_ = a.st.SetPref(prefS3AccessKeyID, strings.TrimSpace(st.s3AccessKey))
				}).
				Style(s.FontSize(settingsTextSize), s.Width(s.Fill)).
				Label(tr("输入 Access Key ID"))
		})

		a.settingsRowSep()

		secretHint := tr("填写对象存储的 Access Key ID 与 Secret Access Key，密钥只存在这台电脑上")
		if prov.SecretHint != "" {
			secretHint = tr(prov.SecretHint)
		}
		a.settingsStackRow("Secret Access Key", secretHint, func() {
			ui.TextInput(skSig).
				Password(true).
				Placeholder(tr("输入 Secret Access Key")).
				OnChange(func() {
					st.s3SecretKey = skSig.Peek()
					_ = a.st.SetPref(prefS3SecretAccessKey, st.s3SecretKey)
				}).
				Style(s.FontSize(settingsTextSize), s.Width(s.Fill)).
				Label(tr("输入 Secret Access Key"))
		})

		a.settingsRowSep()

		a.settingsSwitchRow(tr("路径风格（Path-Style）"), tr("将存储桶名放在路径中（https://host/bucket/…），MinIO、R2 与自建服务建议开启"), psSig, func(on bool) {
			st.s3PathStyle = on
			if a.st != nil {
				_ = a.st.SetPref(prefS3PathStyle, strconv.FormatBool(on))
			}
		})
	})
}

func (a *App) webdavDangerCard(enabledSig, dangerOpen *ui.Signal[bool]) {
	st := &a.webdavSync
	st.init()
	rev := st.sig()
	disabled := func() bool {
		rev.Get()
		return !enabledSig.Get() || a.webdavSnapshotUI().busy || a.webdavTargetKey() == ""
	}

	a.settingsCard(func() {
		ui.Row().Style(
			s.Align(s.Center), s.Gap(spacePair), s.Padding(spaceGroup, spaceInset), s.MinHeight(40), s.Cursor(s.CursorPointer),
		).OnClick(func() {
			dangerOpen.Set(!dangerOpen.Peek())
		}).Children(func() {
			a.settingsRowText(tr("恢复与强制覆盖"), tr("两台电脑内容对不上、又合不回来时才用"))
			ui.Dynamic(func() {
				chev := "chevron-right"
				if dangerOpen.Get() {
					chev = "chevron-down"
				}
				ui.Icon(icons.Get(chev)).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
		})

		ui.Show(dangerOpen, func() {
			a.settingsRowSep()
			a.settingsStackRow(tr("强制覆盖或还原"), tr("日常使用无需点击以下按钮。仅当多台设备内容出现严重分叉、需要强制以其中一端为准时使用；执行前都会自动备份本地文库（gotero.db）兜底。"), func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
					ui.Spacer()
					ui.Button(tr("还原成网盘版…")).
						Style(s.TextColor(s.Palette.Danger)).
						Disabled(disabled).
						OnClick(func() {
							st.askResetRemote = true
							st.askResetSig.Set(true)
						})
					ui.Button(tr("上传覆盖网盘…")).
						Style(s.TextColor(s.Palette.Danger)).
						Disabled(disabled).
						OnClick(func() {
							st.askOverwriteRemote = true
							st.askOverwriteSig.Set(true)
						})
				})
			})
		})
	})

	ui.Watch(st.askResetSig.Get, func(open, _ bool) {
		st.askResetRemote = open
	})
	ui.Watch(st.askOverwriteSig.Get, func(open, _ bool) {
		st.askOverwriteRemote = open
	})

	marginAlert(st.askResetSig,
		tr("确认还原成网盘版？"),
		tr("这台电脑上的当前文库将被替换为网盘中的内容，本机尚未上传的修改不会保留。执行前会自动备份本地文库（gotero.db），如需找回可在数据目录中恢复备份。"),
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: tr("确认还原成网盘版"), Destructive: true, OnClick: a.webdavRunResetToRemote},
	)

	marginAlert(st.askOverwriteSig,
		tr("确认上传覆盖网盘？"),
		tr("网盘中的同步数据将以这台电脑上的当前文库为准重新覆盖，网盘上独有的条目将被标记删除。执行前会自动备份本地文库（gotero.db）作为兜底。"),
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: tr("确认上传覆盖网盘"), Destructive: true, OnClick: a.webdavRunOverwriteRemote},
	)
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

func webdavMsgColor(kind int) s.Color {
	switch kind {
	case webdavMsgOK:
		return s.Palette.Success
	case webdavMsgWarn:
		return s.Palette.Warning
	case webdavMsgErr:
		return s.Palette.Danger
	default:
		return s.Palette.TextMuted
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
			if str, ok := m[k].(string); ok && strings.TrimSpace(str) != "" {
				clean := strings.TrimSpace(str)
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
	str := strings.TrimSpace(raw)
	switch str {
	case "":
		return tr("（空）")
	case "<deleted>", "deleted":
		return tr("已删除")
	case "present":
		return tr("保留条目")
	}
	var unquoted string
	if strings.HasPrefix(str, "\"") && json.Unmarshal([]byte(str), &unquoted) == nil {
		if strings.TrimSpace(unquoted) == "" {
			return tr("（空）")
		}
		return unquoted
	}
	return str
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
