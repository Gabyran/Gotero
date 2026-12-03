package app

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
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
	labelW := float32(76)
	if i18n.Current() == i18n.EnUS {
		labelW = 104
	}

	a.settingsSection(c, tr("跨设备同步（WebDAV）"))
	a.settingsHint(c, tr("通过坚果云、Nextcloud 等标准 WebDAV 网盘，在这台电脑与其他设备之间同步整个文库（包括条目、分类、标签、笔记、批注与文库内附件），无需注册官方云账号。"))

	enabled := a.webdavEnabled()
	if ui.Checkbox(c.Key("webdav-enabled"), &enabled, tr("启用 WebDAV 同步")).FontSize(settingsTextSize).Changed() {
		a.setBoolPref(prefWebDAVEnabled, enabled)
		if enabled {
			normURL := normalizeWebDAVURL(s.urlInput)
			if normURL != "" && !a.webdavFirstSyncDone(normURL) && (snap.remoteHasData || a.webdavLocalObjectCount() > 0) {
				s.mu.Lock()
				s.wizardOpen = true
				s.mu.Unlock()
			}
			a.wakeWebDAVSyncScheduler()
		}
	}

	ui.Column(c).Gap(10).Padding(12).Radius(6).Background(t.Surface).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.settingsLabel(c, tr("网盘地址：")).Width(labelW)
			if ui.TextInput(c.Key("webdav-url"), &s.urlInput).
				FontSize(settingsTextSize).
				Grow(1).
				Placeholder("https://dav.jianguoyun.com/dav/Gotero/").
				Label(tr("网盘地址")).
				Changed() {
				_ = a.st.SetPref(prefWebDAVURL, strings.TrimSpace(s.urlInput))
				a.wakeWebDAVSyncScheduler()
			}
		})
		a.settingsHint(c, tr("坚果云示例：https://dav.jianguoyun.com/dav/Gotero/（同样支持 Nextcloud 等标准 WebDAV 网盘地址）"))

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.settingsLabel(c, tr("用户名：")).Width(labelW)
			if ui.TextInput(c.Key("webdav-username"), &s.userInput).
				FontSize(settingsTextSize).
				Grow(1).
				Placeholder(tr("网盘账号或邮箱")).
				Label(tr("用户名")).
				Changed() {
				_ = a.st.SetPref(prefWebDAVUsername, strings.TrimSpace(s.userInput))
			}
		})

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.settingsLabel(c, tr("应用密码：")).Width(labelW)
			if ui.TextInput(c.Key("webdav-password"), &s.passInput).
				FontSize(settingsTextSize).
				Grow(1).
				Password().
				Placeholder(tr("请在网盘安全设置中生成专用应用密码")).
				Label(tr("应用密码")).
				Changed() {
				_ = a.st.SetPref(prefWebDAVPassword, s.passInput)
			}
		})
		a.settingsHint(c, tr("坚果云请填写在「账户信息 → 安全选项 → 第三方应用管理」中生成的应用密码。密码仅保存在这台电脑本地，不会写入日志。"))

		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if ui.Button(c.Key("webdav-verify"), tr("验证连接")).
				Disabled(snap.busy || strings.TrimSpace(s.urlInput) == "").
				Clicked() {
				a.webdavVerifyConnection()
			}
			if snap.verifyMsg != "" {
				ui.Text(c, snap.verifyMsg).
					FontSize(11.5).
					TextColor(webdavMsgColor(t, snap.verifyKind)).
					Grow(1)
			}
		})
	})

	normURL := normalizeWebDAVURL(s.urlInput)
	localCount := a.webdavLocalObjectCount()
	showWizard := !a.webdavFirstSyncDone(normURL) &&
		(snap.wizardOpen || (enabled && normURL != "" && (snap.remoteHasData || localCount > 0)))
	if showWizard {
		a.webdavFirstSyncWizardSection(c, t, enabled, normURL, localCount, snap)
	}

	a.webdavStatusSection(c, t, enabled, snap)
	a.webdavConflictsSection(c, t, snap)
	a.webdavDangerSection(c, t, enabled, snap)
}

func (a *App) webdavFirstSyncWizardSection(c *ui.Context, t *ui.Theme, enabled bool, normURL string, localCount int, snap webdavUISnapshot) {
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
		Gap(8).
		Padding(12).
		Radius(6).
		Border(1, t.Accent.Alpha(0.45)).
		Background(t.Accent.Alpha(0.06)).
		Children(func() {
			ui.Text(c, tr("首次连接向导")).FontSize(13).Bold()
			ui.Text(c, detected).FontSize(11.5)
			ui.Text(c, tr("首次连接前会自动备份本地文库（gotero.db），原备份文件会保留在数据目录中。请选择首次同步方式：")).
				FontSize(11.5).
				TextColor(t.TextMuted)

			ui.RadioGroup(c, func() {
				ui.Column(c).Gap(6).Children(func() {
					ui.Radio(c.Key("webdav-wizard-merge"), &s.wizardChoice, webdavWizardMerge, tr("双向合并同步")).FontSize(settingsTextSize)
					a.settingsHint(c, tr("合并这台电脑与网盘中的条目、分类与文库内附件，双方数据都会保留（推荐）。"))

					ui.Radio(c.Key("webdav-wizard-reset"), &s.wizardChoice, webdavWizardResetRemote, tr("以网盘为准还原")).FontSize(settingsTextSize)
					a.settingsHint(c, tr("用网盘中的内容替换这台电脑上的当前文库。"))

					ui.Radio(c.Key("webdav-wizard-overwrite"), &s.wizardChoice, webdavWizardOverwriteRemote, tr("上传覆盖网盘")).FontSize(settingsTextSize)
					a.settingsHint(c, tr("以这台电脑上的当前文库为准上传并覆盖网盘内容。"))
				})
			})

			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.PrimaryButton(c.Key("webdav-wizard-confirm"), tr("开始首次同步")).
					Disabled(!enabled || snap.busy || normURL == "").
					Clicked() {
					a.webdavConfirmFirstSync()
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
				if !enabled {
					a.settingsHint(c, tr("请先勾选上方「启用 WebDAV 同步」"))
				}
			})
		})
}

func (a *App) webdavStatusSection(c *ui.Context, t *ui.Theme, enabled bool, snap webdavUISnapshot) {
	s := &a.webdavSync
	a.settingsSection(c, tr("同步状态"))

	ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
		if ui.PrimaryButton(c.Key("webdav-sync-now"), tr("立即同步")).
			Disabled(!enabled || snap.busy || strings.TrimSpace(s.urlInput) == "").
			Clicked() {
			a.webdavSyncNow()
		}

		auto := a.webdavAutoEnabled()
		if ui.Checkbox(c.Key("webdav-auto"), &auto, tr("自动定时同步")).
			FontSize(settingsTextSize).
			Disabled(!enabled).
			Changed() {
			a.setBoolPref(prefWebDAVAuto, auto)
			a.wakeWebDAVSyncScheduler()
		}

		labels := webdavIntervalOptionLabels()
		s.intervalLabel = webdavIntervalOptionLabel(a.webdavIntervalSec())
		if ui.Select(c.Key("webdav-interval"), &s.intervalLabel, labels).
			FontSize(settingsTextSize).
			Width(140).
			Label(tr("定时同步间隔")).
			Disabled(!enabled || !auto).
			Changed() {
			sec := webdavIntervalSecFromLabel(s.intervalLabel)
			_ = a.st.SetPref(prefWebDAVIntervalSec, strconv.Itoa(sec))
			a.wakeWebDAVSyncScheduler()
		}

		if snap.busy && snap.phaseText != "" {
			ui.Text(c, snap.phaseText).FontSize(11.5).TextColor(t.TextMuted)
		}
	})

	lastAt := strings.TrimSpace(a.st.Pref(prefWebDAVLastSyncAt, ""))
	if lastAt == "" {
		lastAt = tr("尚未同步")
	}
	lastSummary := strings.TrimSpace(a.st.Pref(prefWebDAVLastSummary, ""))
	if lastSummary == "" {
		lastSummary = tr("上传 0 · 下载 0 · 跳过 0 · 附件 0 个")
	}

	ui.Column(c).Gap(4).Padding(10, 12).Radius(6).Background(t.Surface).Children(func() {
		if !enabled {
			a.settingsHint(c, tr("当前未开启 WebDAV 同步；勾选「启用 WebDAV 同步」后才能执行立即同步与自动定时同步。"))
		}
		ui.Text(c, tr("最近同步时间：")+lastAt).FontSize(12)
		ui.Text(c, tr("状态摘要：")+lastSummary).FontSize(11.5).TextColor(t.TextMuted)
		if snap.syncMsg != "" {
			ui.Text(c, snap.syncMsg).
				FontSize(11.5).
				TextColor(webdavMsgColor(t, snap.syncKind))
		}
	})
}

func (a *App) webdavConflictsSection(c *ui.Context, t *ui.Theme, snap webdavUISnapshot) {
	s := &a.webdavSync
	header := tr("同步冲突记录")
	if len(snap.conflicts) > 0 {
		header = trf("同步冲突记录（待处理 %d 条）", len(snap.conflicts))
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsSection(c, header)
		ui.Spacer(c)
		if ui.Button(c.Key("webdav-conflicts-refresh"), tr("刷新记录")).Clicked() {
			a.webdavReloadConflicts()
		}
	})
	a.settingsHint(c, tr("多台设备同时修改同一处内容时，系统会自动保留较新的一版，并把未采用的值留在这里供你核对或复制找回，同步过程中不会弹窗打断。"))

	if len(snap.conflicts) == 0 {
		ui.Box(c).Padding(10, 12).Radius(6).Background(t.Surface).Children(func() {
			a.settingsHint(c, tr("当前没有未处理的同步冲突。"))
		})
		return
	}

	ui.Column(c).Gap(8).Children(func() {
		for _, cf := range snap.conflicts {
			cf := cf
			kindLabel, entityTitle := a.webdavConflictEntityLabel(cf)
			fieldLabel := webdavConflictFieldLabel(cf.Field)
			keptVal, lostVal, keptSide, lostSide := webdavConflictSideValues(cf)
			expanded := snap.expandedConflict == cf.ID

			ui.Column(c.Key(fmt.Sprintf("webdav-conflict-card-%d", cf.ID))).
				Gap(6).
				Padding(10, 12).
				Radius(6).
				Border(1, t.Border).
				Background(t.Surface).
				Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, fmt.Sprintf("[%s] %s · %s", kindLabel, entityTitle, fieldLabel)).
							FontSize(12.5).
							Bold().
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
						FontSize(11.5).
						TextColor(t.Danger).
						Selectable()
					ui.Text(c, trf("当前保留的值（%s）：%s", keptSide, keptVal)).
						FontSize(11.5).
						TextColor(t.TextMuted).
						Selectable()

					if expanded {
						ui.Divider(c)
						ui.Column(c).Gap(4).Children(func() {
							if cf.CreatedAt != "" {
								a.settingsHint(c, tr("记录时间：")+cf.CreatedAt)
							}
							a.settingsHint(c, tr("条目标识：")+cf.EntityKey)
							ui.Text(c, tr("这台电脑当时内容：")+webdavCleanConflictValue(cf.LocalValue)).
								FontSize(11.5).
								Selectable()
							ui.Text(c, tr("网盘另一台设备内容：")+webdavCleanConflictValue(cf.RemoteValue)).
								FontSize(11.5).
								Selectable()
							if summary := webdavConflictPayloadSummary(cf); summary != "" {
								ui.Text(c, summary).FontSize(11).TextColor(t.TextMuted).Selectable()
							}
							ui.Row(c).Gap(8).Children(func() {
								if ui.Button(c.Key(fmt.Sprintf("webdav-conflict-copy-%d", cf.ID)), tr("复制未采用的值")).Clicked() {
									c.WriteClipboard(lostVal)
									c.Toast(tr("已复制未采用的值"))
								}
							})
						})
					}
				})
		}
	})
}

func (a *App) webdavDangerSection(c *ui.Context, t *ui.Theme, enabled bool, snap webdavUISnapshot) {
	s := &a.webdavSync
	a.settingsSection(c, tr("出问题时"))
	a.settingsHint(c, tr("日常使用无需点击以下按钮。仅当多台设备内容出现严重分叉、需要强制以其中一端为准时使用；执行前都会自动备份本地文库（gotero.db）兜底。"))

	disabled := !enabled || snap.busy || strings.TrimSpace(s.urlInput) == ""
	ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
		if ui.Button(c.Key("webdav-reset-remote"), tr("还原成网盘版…")).
			Disabled(disabled).
			Clicked() {
			s.askResetRemote = true
		}
		if ui.Button(c.Key("webdav-overwrite-remote"), tr("上传覆盖网盘…")).
			Disabled(disabled).
			Clicked() {
			s.askOverwriteRemote = true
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
